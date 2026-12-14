package api

// CapabilityDiscovery is the console's read-only projection of kubecan's
// current report. Nodes and raw driver parameters stay in the managed cluster.
type CapabilityDiscovery struct {
	Metadata DiscoveryMetadata `json:"metadata"`
	Status   DiscoveryStatus   `json:"status"`
}

type DiscoveryMetadata struct {
	Name       string `json:"name"`
	Generation int64  `json:"generation"`
}

type DiscoveryStatus struct {
	Facts      DiscoveryFacts       `json:"facts"`
	Conditions []DiscoveryCondition `json:"conditions,omitempty"`
}

type DiscoveryFacts struct {
	RuntimeClasses []RuntimeClass `json:"runtimeClasses,omitempty"`
	StorageClasses []StorageClass `json:"storageClasses,omitempty"`
}

type RuntimeClass struct {
	Name          string `json:"name"`
	Handler       string `json:"handler"`
	ReportedNodes *int32 `json:"reportedNodes,omitempty"`
}

type StorageClass struct {
	Name            string `json:"name"`
	Provisioner     string `json:"provisioner"`
	RegisteredNodes *int32 `json:"registeredNodes,omitempty"`
}

type DiscoveryCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	ObservedGeneration int64  `json:"observedGeneration,omitempty"`
	LastTransitionTime string `json:"lastTransitionTime"`
	Reason             string `json:"reason"`
	Message            string `json:"message"`
}
