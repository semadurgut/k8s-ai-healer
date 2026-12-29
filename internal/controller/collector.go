package controller

import (
	"context"
	"fmt"
	"io"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	defaultLogTailLines int64 = 40
	maxLogBytes         int64 = 8192
)

// collectPodDiagnostics gathers container termination details, recent logs,
// and Kubernetes events for an unhealthy pod.
func collectPodDiagnostics(ctx context.Context, clientset kubernetes.Interface, pod *corev1.Pod) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("Pod: %s (Namespace: %s, Phase: %s)\n", pod.Name, pod.Namespace, pod.Status.Phase))

	targetContainer := selectProblemContainer(pod)
	for _, cs := range pod.Status.ContainerStatuses {
		sb.WriteString(fmt.Sprintf("Container: %s | Ready: %t | Restarts: %d\n", cs.Name, cs.Ready, cs.RestartCount))
		if cs.State.Waiting != nil {
			sb.WriteString(fmt.Sprintf("  Waiting: %s - %s\n", cs.State.Waiting.Reason, cs.State.Waiting.Message))
		}
		if cs.LastTerminationState.Terminated != nil {
			term := cs.LastTerminationState.Terminated
			sb.WriteString(fmt.Sprintf("  LastTerminated: Reason=%s ExitCode=%d Message=%s\n",
				term.Reason, term.ExitCode, term.Message))
		}
	}

	if clientset == nil {
		sb.WriteString("Logs/Events: skipped (clientset not initialized)\n")
		return sb.String()
	}

	if targetContainer != "" {
		logs := fetchContainerLogs(ctx, clientset, pod.Namespace, pod.Name, targetContainer)
		sb.WriteString("\n--- Recent Container Logs ---\n")
		if logs == "" {
			sb.WriteString("(no logs available)\n")
		} else {
			sb.WriteString(logs)
			sb.WriteString("\n")
		}
	}

	events := fetchPodEvents(ctx, clientset, pod.Namespace, pod.Name)
	sb.WriteString("\n--- Recent Pod Events ---\n")
	if events == "" {
		sb.WriteString("(no recent events)\n")
	} else {
		sb.WriteString(events)
	}

	return sb.String()
}

// selectProblemContainer returns the name of the container with the highest restart count.
func selectProblemContainer(pod *corev1.Pod) string {
	var selected string
	var maxRestarts int32 = -1

	for _, cs := range pod.Status.ContainerStatuses {
		if cs.RestartCount > maxRestarts {
			maxRestarts = cs.RestartCount
			selected = cs.Name
		}
	}

	if selected == "" && len(pod.Spec.Containers) > 0 {
		selected = pod.Spec.Containers[0].Name
	}
	return selected
}

// fetchContainerLogs tries to retrieve previous terminated container logs first,
// falling back to current container logs if unavailable.
func fetchContainerLogs(ctx context.Context, clientset kubernetes.Interface, namespace, podName, containerName string) string {
	tailLines := defaultLogTailLines
	var lastErr error

	for _, previous := range []bool{true, false} {
		opts := &corev1.PodLogOptions{
			Container: containerName,
			Previous:  previous,
			TailLines: &tailLines,
		}
		stream, err := clientset.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
		if err != nil {
			lastErr = err
			continue
		}

		data, readErr := io.ReadAll(io.LimitReader(stream, maxLogBytes))
		_ = stream.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if trimmed := strings.TrimSpace(string(data)); trimmed != "" {
			return trimmed
		}
	}

	if lastErr != nil {
		return fmt.Sprintf("(log fetch error: %v)", lastErr)
	}
	return ""
}

// fetchPodEvents retrieves up to 5 recent Kubernetes events related to the pod.
func fetchPodEvents(ctx context.Context, clientset kubernetes.Interface, namespace, podName string) string {
	fieldSelector := fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Pod", podName)
	eventList, err := clientset.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fieldSelector,
	})
	if err != nil || len(eventList.Items) == 0 {
		return ""
	}

	start := 0
	if len(eventList.Items) > 5 {
		start = len(eventList.Items) - 5
	}

	var sb strings.Builder
	for _, ev := range eventList.Items[start:] {
		sb.WriteString(fmt.Sprintf("[%s] %s: %s\n", ev.Type, ev.Reason, ev.Message))
	}
	return sb.String()
}
