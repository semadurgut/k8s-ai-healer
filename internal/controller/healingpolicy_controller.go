/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	opsv1alpha1 "github.com/semadurgut/k8s-ai-healer/api/v1alpha1"
)

const (
	defaultRequeueInterval = 10 * time.Second
	postHealRequeue        = 15 * time.Second
	healCooldown           = 30 * time.Second
)

// HealingPolicyReconciler reconciles a HealingPolicy object
type HealingPolicyReconciler struct {
	client.Client
	Scheme    *runtime.Scheme
	Clientset kubernetes.Interface
}

// +kubebuilder:rbac:groups=ops.ai.healer.io,resources=healingpolicies,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=ops.ai.healer.io,resources=healingpolicies/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=ops.ai.healer.io,resources=healingpolicies/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch;delete
// +kubebuilder:rbac:groups="",resources=pods/log,verbs=get
// +kubebuilder:rbac:groups="",resources=events,verbs=get;list;watch

// Reconcile monitors pods in the target namespace, runs RCA on pods exceeding RestartThreshold,
// and performs automated remediation when AutoHeal is enabled.
func (r *HealingPolicyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	var policy opsv1alpha1.HealingPolicy
	if err := r.Get(ctx, req.NamespacedName, &policy); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	targetNS := policy.Spec.TargetNamespace
	if targetNS == "" {
		targetNS = policy.Namespace
	}

	threshold := policy.Spec.RestartThreshold
	if threshold <= 0 {
		threshold = 3
	}

	// Enforce cooldown window to prevent rapid repeated remediation loops.
	if policy.Status.LastHealTime != nil {
		elapsed := time.Since(policy.Status.LastHealTime.Time)
		if elapsed < healCooldown {
			remaining := healCooldown - elapsed
			logger.Info("HealingPolicy in cooldown period", "policy", policy.Name, "remaining", remaining.Round(time.Second))
			return ctrl.Result{RequeueAfter: remaining}, nil
		}
	}

	var podList corev1.PodList
	if err := r.List(ctx, &podList, client.InNamespace(targetNS)); err != nil {
		logger.Error(err, "Failed to list pods in target namespace", "namespace", targetNS)
		return ctrl.Result{RequeueAfter: postHealRequeue}, err
	}

	targetPod, maxRestarts := findUnhealthyPod(&podList, threshold)
	if targetPod == nil {
		if len(policy.Status.Conditions) == 0 {
			meta.SetStatusCondition(&policy.Status.Conditions, metav1.Condition{
				Type:               "Available",
				Status:             metav1.ConditionTrue,
				ObservedGeneration: policy.Generation,
				Reason:             "Monitoring",
				Message:            fmt.Sprintf("Actively monitoring namespace %q (threshold=%d)", targetNS, threshold),
			})
			_ = r.Status().Update(ctx, &policy)
		}
		return ctrl.Result{RequeueAfter: defaultRequeueInterval}, nil
	}

	logger.Info("Unhealthy pod detected",
		"pod", targetPod.Name,
		"namespace", targetPod.Namespace,
		"restarts", maxRestarts,
		"threshold", threshold,
	)
	unhealthyPodsDetectedTotal.WithLabelValues(targetPod.Namespace, policy.Name).Inc()

	diagnostics := collectPodDiagnostics(ctx, r.Clientset, targetPod)
	logger.Info("Collected pod diagnostics", "pod", targetPod.Name, "diagnostics", diagnostics)

	rcaEngine := "gemini"
	if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) == "" {
		rcaEngine = "heuristic"
	}

	rcaStart := time.Now()
	rootCause, err := analyzeRootCause(ctx, policy.Spec.LLMModel, targetPod.Name, diagnostics)
	rcaDuration := time.Since(rcaStart).Seconds()
	if err != nil {
		rcaRequestsTotal.WithLabelValues(rcaEngine, "error").Inc()
		rcaDurationSeconds.WithLabelValues(rcaEngine).Observe(rcaDuration)
		logger.Error(err, "LLM RCA request failed; falling back to heuristic RCA", "pod", targetPod.Name)
		rootCause = heuristicRCA(targetPod.Name, diagnostics)
		rcaRequestsTotal.WithLabelValues("heuristic_fallback", "success").Inc()
	} else {
		rcaRequestsTotal.WithLabelValues(rcaEngine, "success").Inc()
		rcaDurationSeconds.WithLabelValues(rcaEngine).Observe(rcaDuration)
	}

	logger.Info("Root cause analysis completed", "pod", targetPod.Name, "engine", rcaEngine, "durationSec", fmt.Sprintf("%.2f", rcaDuration), "rootCause", rootCause)

	now := metav1.Now()
	policy.Status.LastAnalyzedPod = targetPod.Name
	policy.Status.LastRootCause = rootCause

	actionMsg := fmt.Sprintf("Analyzed unhealthy pod %s (autoHeal=false)", targetPod.Name)
	reason := "Analyzed"

	if policy.Spec.AutoHeal {
		if err := r.Delete(ctx, targetPod); err != nil {
			healingActionsTotal.WithLabelValues(targetPod.Namespace, policy.Name, "failed").Inc()
			logger.Error(err, "Failed to delete unhealthy pod for self-healing", "pod", targetPod.Name)
			return ctrl.Result{RequeueAfter: postHealRequeue}, err
		}
		healingActionsTotal.WithLabelValues(targetPod.Namespace, policy.Name, "healed").Inc()
		policy.Status.HealedCount++
		policy.Status.LastHealTime = &now
		actionMsg = fmt.Sprintf("Deleted unhealthy pod %s to trigger recreation (total healed=%d)", targetPod.Name, policy.Status.HealedCount)
		reason = "Healed"
		logger.Info("Self-healing action executed", "pod", targetPod.Name, "healedCount", policy.Status.HealedCount)
	} else {
		healingActionsTotal.WithLabelValues(targetPod.Namespace, policy.Name, "analyzed_only").Inc()
	}

	meta.SetStatusCondition(&policy.Status.Conditions, metav1.Condition{
		Type:               "Available",
		Status:             metav1.ConditionTrue,
		ObservedGeneration: policy.Generation,
		Reason:             reason,
		Message:            actionMsg,
	})

	if err := r.Status().Update(ctx, &policy); err != nil {
		logger.Error(err, "Failed to update HealingPolicy status", "policy", policy.Name)
		return ctrl.Result{}, err
	}

	return ctrl.Result{RequeueAfter: postHealRequeue}, nil
}

// findUnhealthyPod scans pods and returns the first active pod whose container restart count
// meets or exceeds the configured threshold.
func findUnhealthyPod(podList *corev1.PodList, threshold int32) (*corev1.Pod, int32) {
	for i := range podList.Items {
		pod := &podList.Items[i]
		if pod.DeletionTimestamp != nil {
			continue
		}
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.RestartCount >= threshold {
				return pod, cs.RestartCount
			}
		}
	}
	return nil, 0
}

// SetupWithManager sets up the controller with the Manager.
func (r *HealingPolicyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.Clientset == nil {
		clientset, err := kubernetes.NewForConfig(mgr.GetConfig())
		if err != nil {
			return fmt.Errorf("create kubernetes clientset: %w", err)
		}
		r.Clientset = clientset
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&opsv1alpha1.HealingPolicy{}).
		Named("healingpolicy").
		Complete(r)
}
