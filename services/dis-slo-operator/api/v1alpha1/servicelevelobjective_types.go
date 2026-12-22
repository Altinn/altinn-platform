package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Period is the time span of the budget of an SLO.
// +kubebuilder:validation:Enum="30d"
type Period string

const (
	// Period30Days is a period of 30 days.
	Period30Days Period = "30d"
)

// DeletionPolicy controls what happens to the rule groups in Azure when the
// ServiceLevelObjective is deleted.
// +kubebuilder:validation:Enum=Retain;Delete
type DeletionPolicy string

const (
	// DeletionPolicyRetain keeps the rule groups in Azure. They continue to
	// record.
	DeletionPolicyRetain DeletionPolicy = "Retain"

	// DeletionPolicyDelete deletes the rule groups in Azure.
	DeletionPolicyDelete DeletionPolicy = "Delete"
)

// EventsSLISpec is an SLI that counts requests. It has one query for the
// failed requests and one query for all requests.
type EventsSLISpec struct {
	// errorQuery is the PromQL query for the rate of failed requests, in
	// requests per second. It must return one series. Put the placeholder
	// {{.window}} in the position of the range.
	// +required
	// +kubebuilder:validation:MinLength=1
	ErrorQuery string `json:"errorQuery"`

	// totalQuery is the PromQL query for the rate of all requests, in
	// requests per second. It must return one series. Put the placeholder
	// {{.window}} in the position of the range.
	// +required
	// +kubebuilder:validation:MinLength=1
	TotalQuery string `json:"totalQuery"`
}

// RawSLISpec is an SLI that is not a request count. One query gives the error
// ratio.
type RawSLISpec struct {
	// errorRatioQuery is the PromQL query for the error ratio. It must
	// return a value from 0 to 1.
	// +required
	// +kubebuilder:validation:MinLength=1
	ErrorRatioQuery string `json:"errorRatioQuery"`
}

// SLISpec is the Service Level Indicator (SLI) of the SLO. It measures the
// share of failed requests. Set exactly one form.
// +kubebuilder:validation:XValidation:rule="(has(self.events) ? 1 : 0) + (has(self.raw) ? 1 : 0) == 1",message="Set exactly one SLI form: events or raw."
type SLISpec struct {
	// events is the SLI form for a service that counts requests.
	// +optional
	Events *EventsSLISpec `json:"events,omitempty"`

	// raw is the SLI form for an error ratio that is not a request count.
	// +optional
	Raw *RawSLISpec `json:"raw,omitempty"`
}

// AlertingSpec holds the alert settings of the SLO.
type AlertingSpec struct {
	// enabled turns on the alerts of the SLO. With false, the SLO shows only
	// on the dashboard.
	// +optional
	// +kubebuilder:default=false
	Enabled bool `json:"enabled,omitempty"`

	// minFailures is the guard for page alerts. A page fires only if its
	// long window has at least this number of failed requests. When this
	// field is not set, the operator uses the platform default.
	// +optional
	// +kubebuilder:validation:Minimum=0
	MinFailures *int32 `json:"minFailures,omitempty"`

	// lowTrafficDamping makes the alerts less sensitive in a period with few
	// requests. With true, an alert divides the error rate of a window by
	// the larger of two request rates: the request rate in the window, and
	// the average request rate of the last 30 days. When this field is not
	// set, the operator uses the platform default.
	// +optional
	LowTrafficDamping *bool `json:"lowTrafficDamping,omitempty"`
}

// ServiceLevelObjectiveSpec defines the desired state of
// ServiceLevelObjective.
type ServiceLevelObjectiveSpec struct {
	// service is the name of the service. It must be a DNS label: lower-case
	// letters, digits and "-", at most 63 characters. It must start and end
	// with a letter or a digit. The operator puts it in the label "service"
	// of each recorded series, so it cannot change.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="service is immutable"
	Service string `json:"service"`

	// objective is the share of requests that must succeed, as a percent in
	// a string, for example "99.9". It must be greater than 0 and less than
	// 100.
	// +required
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9]{1,2}([.][0-9]+)?$') && double(self) > 0.0 && double(self) < 100.0",message="objective must be a number greater than 0 and less than 100, for example 99.9"
	Objective string `json:"objective"`

	// period is the time span of the budget. This API version accepts only
	// 30d. When this field is not set, the period is 30d.
	// +optional
	Period Period `json:"period,omitempty"`

	// sli is the Service Level Indicator (SLI) of the SLO. Set exactly one
	// form: events or raw.
	// +required
	SLI SLISpec `json:"sli"`

	// alerting holds the alert settings of the SLO. When this field is not
	// set, the alerts are off.
	// +optional
	Alerting *AlertingSpec `json:"alerting,omitempty"`

	// deletionPolicy controls what happens to the rule groups in Azure when
	// this resource is deleted. With Retain, the rule groups continue to
	// record.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ServiceLevelObjectiveStatus defines the observed state of
// ServiceLevelObjective.
type ServiceLevelObjectiveStatus struct {
	// conditions represent the current state of this ServiceLevelObjective.
	// The condition types are Ready and RulesReady.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// ruleGroupIds holds the Azure resource IDs of the rule groups of this
	// SLO.
	// +listType=atomic
	// +optional
	RuleGroupIDs []string `json:"ruleGroupIds,omitempty"`

	// observedGeneration is the latest generation reconciled by the
	// controller.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

// ConditionType represents status condition type names used by
// ServiceLevelObjective.
type ConditionType string

const (
	// ConditionReady aggregates the other conditions. It is False for an
	// invalid spec.
	ConditionReady ConditionType = "Ready"

	// ConditionRulesReady reports the rule groups in Azure.
	ConditionRulesReady ConditionType = "RulesReady"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=slo
// +kubebuilder:printcolumn:name="Service",type="string",JSONPath=".spec.service"
// +kubebuilder:printcolumn:name="Objective",type="string",JSONPath=".spec.objective"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Reason",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].reason"
// +kubebuilder:validation:XValidation:rule="size(self.metadata.name) <= 63",message="metadata.name must be at most 63 characters: the operator puts the name in the names of the rule groups"

// ServiceLevelObjective is the Schema for the servicelevelobjectives API.
type ServiceLevelObjective struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of ServiceLevelObjective.
	// +required
	Spec ServiceLevelObjectiveSpec `json:"spec"`

	// status defines the observed state of ServiceLevelObjective.
	// +optional
	Status ServiceLevelObjectiveStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// ServiceLevelObjectiveList contains a list of ServiceLevelObjective.
type ServiceLevelObjectiveList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []ServiceLevelObjective `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ServiceLevelObjective{}, &ServiceLevelObjectiveList{})
		return nil
	})
}
