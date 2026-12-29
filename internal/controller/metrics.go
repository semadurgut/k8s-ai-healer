package controller

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	unhealthyPodsDetectedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "k8s_ai_healer_unhealthy_pods_detected_total",
			Help: "Total number of unhealthy pods detected exceeding the restart threshold.",
		},
		[]string{"namespace", "policy"},
	)

	healingActionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "k8s_ai_healer_healing_actions_total",
			Help: "Total number of self-healing actions taken by result.",
		},
		[]string{"namespace", "policy", "result"},
	)

	rcaRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "k8s_ai_healer_rca_requests_total",
			Help: "Total number of root cause analysis executions by engine and status.",
		},
		[]string{"engine", "status"},
	)

	rcaDurationSeconds = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "k8s_ai_healer_rca_duration_seconds",
			Help:    "Duration of root cause analysis calls in seconds.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"engine"},
	)
)

func init() {
	metrics.Registry.MustRegister(
		unhealthyPodsDetectedTotal,
		healingActionsTotal,
		rcaRequestsTotal,
		rcaDurationSeconds,
	)
}
