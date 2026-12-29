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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// EDIT THIS FILE!  THIS IS SCAFFOLDING FOR YOU TO OWN!
// NOTE: json tags are required.  Any new fields you add must have json tags for the fields to be serialized.

// HealingPolicySpec defines the desired state of HealingPolicy
type HealingPolicySpec struct {
	// INSERT ADDITIONAL SPEC FIELDS - desired state of cluster
	// Important: Run "make" to regenerate code after modifying this file
	// The following markers will use OpenAPI v3 schema to validate the value
	// More info: https://book.kubebuilder.io/reference/markers/crd-validation.html

	//TargetNamespace specifies the Kubernetes namespace to monitor for unhealthy pods.
	// +kubebuilder:validation:MinLength=1
	TargetNamespace string `json:"targetNamespace"`

	// RestartThreshold defines the container restart count threshold before triggering RCA and healing.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=3
	// +optional
	RestartThreshold int32 `json:"restartThreshold,omitempty"`

	// AutoHeal determines whether the operator executes automated remediation after root cause analysis.
	// +kubebuilder:default=true
	// +optional
	AutoHeal bool `json:"autoHeal,omitempty"`

	// LLMModel specifies the language model identifier used for root cause analysis.
	// +kubebuilder:default="gemini-3.5-flash-lite"
	// +optional
	LLMModel string `json:"llmModel,omitempty"`
}

// HealingPolicyStatus defines the observed state of HealingPolicy.
type HealingPolicyStatus struct {
	// INSERT ADDITIONAL STATUS FIELD - define observed state of cluster
	// Important: Run "make" to regenerate code after modifying this file

	// For Kubernetes API conventions, see:
	// https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md#typical-status-properties

	// LastAnalyzedPod holds the name of the most recently analyzed unhealthy pod.
	// +optional
	LastAnalyzedPod string `json:"lastAnalyzedPod,omitempty"`

	// LastRootCause stores the summary of the latest LLM-generated root cause analysis.
	// +optional
	LastRootCause string `json:"lastRootCause,omitempty"`

	// HealedCount tracks the total number of remediation actions performed by this policy.
	// +optional
	HealedCount int32 `json:"healedCount,omitempty"`

	// LastHealTime records the timestamp of the most recent healing action.
	// +optional
	LastHealTime *metav1.Time `json:"lastHealTime,omitempty"`

	// conditions represent the current state of the HealingPolicy resource.
	// Each condition has a unique type and reflects the status of a specific aspect of the resource.
	//
	// Standard condition types include:
	// - "Available": the resource is fully functional
	// - "Progressing": the resource is being created or updated
	// - "Degraded": the resource failed to reach or maintain its desired state
	//
	// The status of each condition is one of True, False, or Unknown.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

// HealingPolicy is the Schema for the healingpolicies API
type HealingPolicy struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of HealingPolicy
	// +required
	Spec HealingPolicySpec `json:"spec"`

	// status defines the observed state of HealingPolicy
	// +optional
	Status HealingPolicyStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// HealingPolicyList contains a list of HealingPolicy
type HealingPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []HealingPolicy `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &HealingPolicy{}, &HealingPolicyList{})
		return nil
	})
}
