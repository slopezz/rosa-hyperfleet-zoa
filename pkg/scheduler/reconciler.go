package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/executor"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/metrics"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

type Reconciler struct {
	executionStore  store.ExecutionStore
	breakglassStore store.BreakglassStore
	kubeClient      kubernetes.Interface
	executor        *executor.Executor
	cfg             *config.Config
	logger          *slog.Logger
}

func NewReconciler(executionStore store.ExecutionStore, breakglassStore store.BreakglassStore, kubeClient kubernetes.Interface, exec *executor.Executor, cfg *config.Config, logger *slog.Logger) *Reconciler {
	return &Reconciler{
		executionStore:  executionStore,
		breakglassStore: breakglassStore,
		kubeClient:      kubeClient,
		executor:        exec,
		cfg:             cfg,
		logger:          logger,
	}
}

// Run performs the reconciliation loop:
//  1. Poll async Jobs: dispatched → succeeded/failed
//  2. Timeout dispatched executions
//  3. Expire TA approval windows (expireApprovalExecutions)
//  4. GC terminal executions (kube + MarkCleaned)
//  5. Orphan GC (Jobs without Dynamo rows)
//  6. Stale must-gather pods
//     7–9. Break-glass hygiene: expireApprovalBreakglass, garbageCollectBreakglass, orphanGCBreakglass
func (r *Reconciler) Run(ctx context.Context) error {
	start := time.Now()
	r.logger.Info("reconciler starting")

	var phaseErrors int

	if err := r.pollAsyncJobs(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarTA, "poll_async_jobs")
		phaseErrors++
	}

	if err := r.timeoutDispatched(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarTA, "timeout_dispatched")
		phaseErrors++
	}

	if err := r.expireApprovalExecutions(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarTA, workerPhaseExpireApproval)
		phaseErrors++
	}

	if err := r.garbageCollect(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarTA, "garbage_collect")
		phaseErrors++
	}

	if err := r.orphanGC(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarTA, "orphan_gc")
		phaseErrors++
	}

	if err := r.cleanupStaleMustGatherPods(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarTA, "cleanup_stale_must_gather_pods")
		phaseErrors++
	}

	if err := r.expireApprovalBreakglass(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarBreakglass, workerPhaseExpireApproval)
		phaseErrors++
	}
	if err := r.garbageCollectBreakglass(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarBreakglass, "garbage_collect")
		phaseErrors++
	}
	if err := r.orphanGCBreakglass(ctx); err != nil {
		logWorkerPhaseError(r.logger, err, PillarBreakglass, "orphan_gc")
		phaseErrors++
	}

	elapsed := time.Since(start)
	r.logger.Info("reconciler completed",
		"duration_ms", elapsed.Milliseconds(),
		"phase_errors", phaseErrors,
	)

	metrics.EmitReconciler(r.cfg.TargetCluster, elapsed.Milliseconds(), phaseErrors)

	// Returning an error causes the Lambda invocation to report failure, which
	// surfaces as AWS CloudWatch Lambda Errors metric. This enables native AWS
	// monitoring and alarms without requiring custom metric queries.
	if phaseErrors > 0 {
		return fmt.Errorf("reconciler completed with %d phase errors", phaseErrors)
	}
	return nil
}

func (r *Reconciler) timeoutDispatched(ctx context.Context) error {
	dispatched, err := r.executionStore.QueryByTargetAndStatus(ctx, r.cfg.TargetCluster, store.StatusDispatched)
	if err != nil {
		return err
	}

	var timedOut int
	for i, exec := range dispatched {
		if i >= r.cfg.MaxBatchPerTick || ctx.Err() != nil {
			break
		}

		timeout := time.Duration(exec.TimeoutSeconds) * time.Second
		if timeout == 0 {
			timeout = time.Duration(r.cfg.ExecutionDeadlineSeconds) * time.Second
		}

		// Async executions get extra scheduling overhead added to their timeout.
		// The TA's TimeoutSeconds is the actual execution budget. The overhead
		// accounts for GSI propagation + reconciler cadence + Job scheduling —
		// platform concerns invisible to TA authors.
		if exec.ExecutionMode == "async" {
			timeout += time.Duration(r.cfg.AsyncSchedulingOverheadSeconds) * time.Second
		}

		dispatchedAt := exec.DispatchedAt
		if dispatchedAt == "" {
			dispatchedAt = exec.CreatedAt
		}

		t, err := time.Parse(time.RFC3339Nano, dispatchedAt)
		if err != nil {
			r.logger.Warn("failed to parse dispatchedAt", "execution_id", exec.ID, "error", err)
			continue
		}

		if time.Since(t) > timeout {
			r.logger.Warn("execution exceeded timeout, marking as timed_out",
				"execution_id", exec.ID,
				"age", time.Since(t).String(),
				"timeout", timeout.String())

			if err := r.executionStore.TransitionStatus(ctx, exec.ID, store.StatusDispatched, store.StatusTimedOut); err != nil {
				r.logger.Error("failed to transition to timed_out", "pillar", PillarTA, "phase", "timeout_dispatched", "execution_id", exec.ID, "error", err)
				continue
			}
			metrics.EmitExecution(r.cfg.TargetCluster, exec.Action, string(store.StatusTimedOut), exec.ExecutionMode, exec.Scope, exec.Type, time.Since(t).Milliseconds())

			if exec.ExecutionMode == "async" {
				jobName := "zoa-" + exec.ID
				background := metav1.DeletePropagationBackground
				if err := r.kubeClient.BatchV1().Jobs(r.cfg.JobsNamespace).Delete(ctx, jobName, metav1.DeleteOptions{
					PropagationPolicy: &background,
				}); err != nil {
					r.logger.Warn("failed to delete timed-out job (may not exist)", "execution_id", exec.ID, "error", err)
				}
			}

			timedOut++
		}
	}

	if timedOut > 0 {
		r.logger.Info("timed out executions", "count", timedOut)
	}
	return nil
}

func (r *Reconciler) pollAsyncJobs(ctx context.Context) error {
	allDispatched, err := r.executionStore.QueryByTargetAndStatus(ctx, r.cfg.TargetCluster, store.StatusDispatched)
	if err != nil {
		return err
	}

	asyncDispatched := make([]*store.Execution, 0, len(allDispatched))
	for _, exec := range allDispatched {
		if exec.ExecutionMode == "async" {
			asyncDispatched = append(asyncDispatched, exec)
		}
	}

	var completed int
	for i, exec := range asyncDispatched {
		if i >= r.cfg.MaxBatchPerTick || ctx.Err() != nil {
			break
		}
		jobName := "zoa-" + exec.ID
		job, err := r.kubeClient.BatchV1().Jobs(r.cfg.JobsNamespace).Get(ctx, jobName, metav1.GetOptions{})
		if err != nil {
			r.logger.Debug("job not found (may not be created yet)", "execution_id", exec.ID, "error", err)
			continue
		}

		status := jobStatus(job)
		if status == "" {
			continue
		}

		var durationMs int64
		if exec.DispatchedAt != "" {
			if t, err := exec.DispatchedAtTime(); err == nil {
				durationMs = time.Since(t).Milliseconds()
			}
		}

		updates := map[string]interface{}{
			"durationMs": durationMs,
		}

		if r.executor != nil {
			outBytes, lgBytes, outFormat := r.executor.ArtifactSizes(ctx, exec.ID)
			if outBytes > 0 {
				updates["outputBytes"] = outBytes
				updates["outputFormat"] = outFormat
			}
			if lgBytes > 0 {
				updates["logBytes"] = lgBytes
			}
		}

		if err := r.executionStore.TransitionWithMetadata(ctx, exec.ID, store.StatusDispatched, status, updates); err != nil {
			r.logger.Warn("failed to transition async execution", "execution_id", exec.ID, "target_status", status, "error", err)
			continue
		}
		metrics.EmitExecution(r.cfg.TargetCluster, exec.Action, string(status), exec.ExecutionMode, exec.Scope, exec.Type, durationMs)

		r.logger.Info("async execution completed", "execution_id", exec.ID, "status", status, "duration_ms", durationMs)
		completed++
	}

	if completed > 0 {
		r.logger.Info("polled async jobs", "completed", completed, "checked", len(asyncDispatched))
	}
	return nil
}

func jobStatus(job *batchv1.Job) store.Status {
	for _, c := range job.Status.Conditions {
		if c.Type == batchv1.JobComplete && c.Status == "True" {
			return store.StatusSucceeded
		}
		if c.Type == batchv1.JobFailed && c.Status == "True" {
			return store.StatusFailed
		}
	}
	return ""
}
