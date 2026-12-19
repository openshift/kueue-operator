/*
Copyright 2024.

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

package configmap

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/component-base/config/v1alpha1"
	"k8s.io/component-base/featuregate"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	configapi "sigs.k8s.io/kueue/apis/config/v1beta2"
	"sigs.k8s.io/kueue/pkg/features"

	kueue "github.com/openshift/kueue-operator/pkg/apis/kueueoperator/v1"
	"github.com/openshift/kueue-operator/pkg/util"
)

const controllerManagerConfigYaml = "controller_manager_config.yaml"

func BuildConfigMap(namespace string, kueueCfg kueue.KueueConfiguration, gvrToKind map[string]string, draAPIsAvailable, draConsumableCapacityEnabled bool, tlsOpts *configapi.TLSOptions) (*corev1.ConfigMap, error) {
	config, err := defaultKueueConfigurationTemplate(namespace, kueueCfg, gvrToKind, draAPIsAvailable, draConsumableCapacityEnabled, tlsOpts)
	if err != nil {
		return nil, err
	}
	cfg, err := yaml.Marshal(config)
	if err != nil {
		return nil, err
	}
	cfgMap := &corev1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "kueue-manager-config",
			Namespace: namespace,
		},
		Data: map[string]string{controllerManagerConfigYaml: string(cfg)},
	}
	return cfgMap, nil
}

func mapOperatorIntegrationsToKueue(integrations *kueue.Integrations) *configapi.Integrations {

	return &configapi.Integrations{
		Frameworks:         buildFrameworkList(integrations.Frameworks),
		ExternalFrameworks: buildExternalFrameworkList(integrations.ExternalFrameworks),
		LabelKeysToCopy:    buildLabelKeysCopy(integrations.LabelKeysToCopy),
	}
}

func buildFrameworkList(kueuelist []kueue.KueueIntegration) []string {
	// Upstream kueue uses lowercase names for these.
	// This does not fit our api review so we are converted before building it into
	// the configmap.
	conversionMap := map[string]string{}
	conversionMap[string(kueue.KueueIntegrationBatchJob)] = "batch/job"
	conversionMap[string(kueue.KueueIntegrationMPIJob)] = "kubeflow.org/mpijob"
	conversionMap[string(kueue.KueueIntegrationRayJob)] = "ray.io/rayjob"
	conversionMap[string(kueue.KueueIntegrationRayCluster)] = "ray.io/raycluster"
	conversionMap[string(kueue.KueueIntegrationRayService)] = "ray.io/rayservice"
	conversionMap[string(kueue.KueueIntegrationJobSet)] = "jobset.x-k8s.io/jobset"
	conversionMap[string(kueue.KueueIntegrationPaddleJob)] = "kubeflow.org/paddlejob"
	conversionMap[string(kueue.KueueIntegrationPyTorchJob)] = "kubeflow.org/pytorchjob"
	conversionMap[string(kueue.KueueIntegrationTFJob)] = "kubeflow.org/tfjob"
	conversionMap[string(kueue.KueueIntegrationXGBoostJob)] = "kubeflow.org/xgboostjob"
	conversionMap[string(kueue.KueueIntegrationAppWrapper)] = "workload.codeflare.dev/appwrapper"
	conversionMap[string(kueue.KueueIntegrationPod)] = "pod"
	conversionMap[string(kueue.KueueIntegrationDeployment)] = "deployment"
	conversionMap[string(kueue.KueueIntegrationLeaderWorkerSet)] = "leaderworkerset.x-k8s.io/leaderworkerset"
	conversionMap[string(kueue.KueueIntegrationStatefulSet)] = "statefulset"
	conversionMap[string(kueue.KueueIntegrationTrainJob)] = "trainer.kubeflow.org/trainjob"
	conversionMap[string(kueue.KueueIntegrationSparkApplication)] = "sparkoperator.k8s.io/sparkapplication"
	conversionMap[string(kueue.KueueIntegrationDisaggregatedSet)] = "disaggregatedset.x-k8s.io/disaggregatedset"

	ret := make([]string, 0, len(kueuelist))
	for _, val := range kueuelist {
		ret = append(ret, conversionMap[string(val)])
	}
	return ret
}

func buildExternalFrameworkList(kueuelist []kueue.ExternalFramework) []string {
	ret := make([]string, 0, len(kueuelist))
	for _, val := range kueuelist {
		ret = append(ret, fmt.Sprintf("%s.%s.%s", val.Resource, val.Version, val.Group))
	}
	return ret
}

func buildLabelKeysCopy(labelKeys []kueue.LabelKeys) []string {
	ret := make([]string, 0, len(labelKeys))
	for _, val := range labelKeys {
		ret = append(ret, val.Key)
	}
	return ret
}

func mapOperatorMultiKueueToKueue(multiKueue *kueue.MultiKueue, gvrToKind map[string]string) *configapi.MultiKueue {
	if multiKueue == nil {
		return nil
	}
	config := &configapi.MultiKueue{
		ExternalFrameworks: buildMultiKueueExternalFrameworkList(multiKueue.ExternalFrameworks, gvrToKind),
	}
	if multiKueue.ClusterProfile != nil {
		config.ClusterProfile = &configapi.ClusterProfile{}
		for _, provider := range multiKueue.ClusterProfile.AccessProviders {
			config.ClusterProfile.AccessProviders = append(config.ClusterProfile.AccessProviders, configapi.ClusterProfileAccessProvider{
				Name: provider.Name,
				ExecConfig: clientcmdapi.ExecConfig{
					APIVersion:         provider.ExecConfig.APIVersion,
					Command:            provider.ExecConfig.Command,
					Args:               slices.Clone(provider.ExecConfig.Args),
					ProvideClusterInfo: provider.ExecConfig.ProvideClusterInfo,
					InteractiveMode:    clientcmdapi.ExecInteractiveMode(provider.ExecConfig.InteractiveMode),
				},
			})
		}
	}
	return config
}

func buildMultiKueueExternalFrameworkList(kueuelist []kueue.ExternalFramework, gvrToKind map[string]string) []configapi.MultiKueueExternalFramework {
	ret := make([]configapi.MultiKueueExternalFramework, 0, len(kueuelist))
	for _, val := range kueuelist {
		kind := val.Resource
		if k, ok := gvrToKind[fmt.Sprintf("%s/%s/%s", val.Group, val.Version, val.Resource)]; ok {
			kind = k
		}
		ret = append(ret, configapi.MultiKueueExternalFramework{
			Name: fmt.Sprintf("%s.%s.%s", kind, val.Version, val.Group),
		})
	}
	return ret
}

func buildManagedJobsWithoutQueueName(workloadManagement kueue.WorkloadManagement) bool {
	return workloadManagement.LabelPolicy == kueue.LabelPolicyNone
}

func buildWaitForPodsReady(gangSchedulingPolicy kueue.GangScheduling) *configapi.WaitForPodsReady {
	switch gangSchedulingPolicy.Policy {
	case kueue.GangSchedulingPolicyByWorkload:
		w := &configapi.WaitForPodsReady{
			BlockAdmission: blockAdmission(gangSchedulingPolicy.ByWorkload),
		}
		bw := gangSchedulingPolicy.ByWorkload
		if bw != nil {
			if bw.TimeoutSeconds > 0 {
				w.Timeout = v1.Duration{Duration: time.Duration(bw.TimeoutSeconds) * time.Second}
			}
			if bw.RecoveryTimeoutSeconds != nil {
				w.RecoveryTimeout = &v1.Duration{Duration: time.Duration(*bw.RecoveryTimeoutSeconds) * time.Second}
			}
			w.RequeuingStrategy = buildRequeuingStrategy(&bw.RequeuingStrategy)
		}
		return w
	case kueue.GangSchedulingPolicyNone:
		return &configapi.WaitForPodsReady{
			Timeout:        v1.Duration{Duration: 365 * 24 * time.Hour},
			BlockAdmission: ptr.To(false),
		}
	default:
		// Defaults to the values Kueue enforces internally for waitForPodsReady.
		return nil
	}
}

func buildRequeuingStrategy(s *kueue.RequeuingStrategy) *configapi.RequeuingStrategy {
	if s.RetryLimit == 0 && s.BackoffBaseSeconds == 0 && s.BackoffMaxSeconds == 0 && s.TimeReference == "" {
		return nil
	}
	out := &configapi.RequeuingStrategy{}
	if s.RetryLimit != 0 {
		out.BackoffLimitCount = ptr.To(s.RetryLimit)
	}
	if s.BackoffBaseSeconds != 0 {
		out.BackoffBaseSeconds = ptr.To(s.BackoffBaseSeconds)
	}
	if s.BackoffMaxSeconds != 0 {
		out.BackoffMaxSeconds = ptr.To(s.BackoffMaxSeconds)
	}
	if s.TimeReference != "" {
		ts := configapi.RequeuingTimestamp(s.TimeReference)
		out.Timestamp = &ts
	}
	return out
}

func blockAdmission(admission *kueue.ByWorkload) *bool {
	if admission == nil {
		return ptr.To(false)
	}
	if admission.Admission == kueue.GangSchedulingWorkloadAdmissionSequential {
		return ptr.To(true)
	} else {
		return ptr.To(false)
	}
}

func buildFairSharing(preemption kueue.Preemption) *configapi.FairSharing {
	switch preemption.PreemptionPolicy {
	case kueue.PreemptionStrategyFairsharing:
		return &configapi.FairSharing{PreemptionStrategies: []configapi.PreemptionStrategy{configapi.LessThanOrEqualToFinalShare, configapi.LessThanInitialShare}}
	default:
		return nil
	}
}

func buildResources(resources kueue.Resources, draAPIsAvailable, draConsumableCapacityEnabled bool) *configapi.Resources {
	// The DRA GA API (resource.k8s.io/v1 DeviceClass) is required for the operand
	// to process deviceClassMappings. When it is not served on the cluster
	// (e.g. OCP < 4.21), drop the mappings entirely so the
	// rendered configuration does not reference device sources whose feature
	// gates are disabled , which the operand would reject
	// during configuration validation.
	if !draAPIsAvailable {
		return nil
	}
	if len(resources.DeviceClassMappings) == 0 {
		return nil
	}

	mappings := make([]configapi.DeviceClassMapping, 0, len(resources.DeviceClassMappings))
	renderedDeviceClasses := make(map[corev1.ResourceName]struct{})

	for _, m := range resources.DeviceClassMappings {
		deviceClassNames := make([]corev1.ResourceName, 0, len(m.DeviceClassNames))

		for _, name := range m.DeviceClassNames {
			deviceClassNames = append(deviceClassNames, corev1.ResourceName(name))
		}

		mapping := configapi.DeviceClassMapping{
			Name:             corev1.ResourceName(m.Name),
			DeviceClassNames: deviceClassNames,
		}

		for _, s := range m.Sources {
			switch s.Type {
			case kueue.DeviceClassSourceTypeCounter:
				source := configapi.DeviceClassSourceConfig{
					Counter: &configapi.DeviceClassCounterSource{
						Name:   s.Counter.Name,
						Driver: s.Counter.Driver,
					},
				}
				if s.Counter.DeviceSelector.CEL.Expression != "" {
					source.Counter.DeviceSelector = resourcev1.DeviceSelector{
						CEL: &resourcev1.CELDeviceSelector{
							Expression: s.Counter.DeviceSelector.CEL.Expression,
						},
					}
				}
				mapping.Sources = append(mapping.Sources, source)
			case kueue.DeviceClassSourceTypeCapacity:
				if !draConsumableCapacityEnabled {
					continue
				}
				source := configapi.DeviceClassSourceConfig{
					Capacity: &configapi.DeviceClassCapacitySource{
						Name:   resourcev1.QualifiedName(s.Capacity.Name),
						Driver: s.Capacity.Driver,
					},
				}
				if s.Capacity.DeviceSelector.CEL.Expression != "" {
					source.Capacity.DeviceSelector = resourcev1.DeviceSelector{
						CEL: &resourcev1.CELDeviceSelector{Expression: s.Capacity.DeviceSelector.CEL.Expression},
					}
				}
				mapping.Sources = append(mapping.Sources, source)
			}
		}

		// A mapping whose only sources are dropped (Capacity sources when the
		// DRAConsumableCapacity gate is disabled) turns into a device-count
		// mapping. Kueue rejects two device-count mappings covering the same
		// DeviceClass, so each DeviceClass stays on the first mapping that
		// renders it.
		if len(mapping.Sources) == 0 {
			kept := mapping.DeviceClassNames[:0]
			for _, name := range mapping.DeviceClassNames {
				if _, rendered := renderedDeviceClasses[name]; !rendered {
					kept = append(kept, name)
				}
			}
			mapping.DeviceClassNames = kept
			if len(mapping.DeviceClassNames) == 0 {
				continue
			}
		}

		for _, name := range mapping.DeviceClassNames {
			renderedDeviceClasses[name] = struct{}{}
		}

		mappings = append(mappings, mapping)
	}

	return &configapi.Resources{
		DeviceClassMappings: mappings,
	}
}

// draDefaultOnGates are the Kueue DRA integration feature gates that are enabled
// by default in the operand (Kueue 0.19+ for the base/extended/partitionable gates,
// 0.21+ for consumable-capacity and prioritized-list). They all depend on
// KueueDRAIntegration, so they must be disabled together: enabling a sub-gate while
// the parent is disabled fails the operand's configuration validation.
var draDefaultOnGates = []featuregate.Feature{
	features.KueueDRAIntegration,
	features.KueueDRAIntegrationExtendedResource,
	features.KueueDRAIntegrationPartitionableDevices,
	features.KueueDRAIntegrationConsumableCapacity,
	features.KueueDRAIntegrationPrioritizedList,
}

func buildFeatureGates(kueueCfg kueue.KueueConfiguration, draAPIsAvailable, draConsumableCapacityEnabled bool) map[string]bool {
	gates := []struct {
		name    featuregate.Feature
		enabled bool
	}{
		{
			// KueueDRAIntegration, KueueDRAIntegrationExtendedResource, and
			// KueueDRAIntegrationPartitionableDevices are enabled by default in Kueue 0.19+.
			// Enable when consumable-capacity DRA is configured.
			name:    features.KueueDRAIntegrationConsumableCapacity,
			enabled: draConsumableCapacityEnabled && util.HasSourceOfType(kueueCfg.Resources, kueue.DeviceClassSourceTypeCapacity),
		},
		{
			// PriorityBoost is Alpha in Kueue, so we explicitly enable it. Once it
			// graduates to Beta in upstream Kueue, it will be enabled by default and this
			// explicit enablement won't be necessary. It is unconditional because the
			// boost is set per Workload through spec.priorityBoost, so no operator
			// configuration exists to derive it from. Writing true stays valid after the
			// gate locks at GA, because gate validation rejects only a value that
			// differs from a locked default.
			name:    features.PriorityBoost,
			enabled: true,
		},
		{
			// SparkApplicationIntegration is Alpha in Kueue, so we explicitly enable it
			// when SparkApplication is in the frameworks list. Once it graduates to Beta in upstream
			// Kueue, it will be enabled by default and this explicit enablement won't be necessary.
			name:    features.SparkApplicationIntegration,
			enabled: slices.Contains(kueueCfg.Integrations.Frameworks, kueue.KueueIntegrationSparkApplication),
		},
		{
			// DisaggregatedSetIntegration is Alpha in Kueue, so we explicitly enable it
			// when DisaggregatedSet is in the frameworks list. Once it graduates to Beta in upstream
			// Kueue, it will be enabled by default and this explicit enablement won't be necessary.
			name:    features.DisaggregatedSetIntegration,
			enabled: slices.Contains(kueueCfg.Integrations.Frameworks, kueue.KueueIntegrationDisaggregatedSet),
		},
		{
			// ShortWorkloadNames prevents workload names from exceeding the 63-char
			// Kubernetes label-value limit in the MultiKueue external-frameworks adapter.
			// See https://issues.redhat.com/browse/OCPBUGS-82009.
			name: features.ShortWorkloadNames,
			enabled: len(kueueCfg.Integrations.ExternalFrameworks) > 0 ||
				(kueueCfg.MultiKueue != nil && len(kueueCfg.MultiKueue.ExternalFrameworks) > 0),
		},
	}

	featureGates := map[string]bool{}
	for _, g := range gates {
		if g.enabled {
			featureGates[string(g.name)] = true
		}
	}
	// When the DRA GA API (resource.k8s.io/v1 DeviceClass) is not served on the
	// cluster, explicitly disable the default-on DRA integration gates. Otherwise
	// the operand registers a watch on resource.k8s.io/v1 DeviceClass that never
	// syncs, crash-looping the kueue-controller-manager (e.g. OCP < 4.21).
	if !draAPIsAvailable {
		for _, name := range draDefaultOnGates {
			featureGates[string(name)] = false
		}
	}
	if len(featureGates) == 0 {
		return nil
	}
	return featureGates
}

func buildControllerMetrics(cm kueue.ControllerManager) []configapi.ControllerMetricsCustomLabel {
	labels := make([]configapi.ControllerMetricsCustomLabel, 0, len(cm.Metrics.CustomLabels))
	for _, l := range cm.Metrics.CustomLabels {
		entry := configapi.ControllerMetricsCustomLabel{
			Name: l.Name,
		}
		if l.SourceKey.SourceType == kueue.SourceAnnotation {
			entry.SourceAnnotationKey = l.SourceKey.Annotation.Key
		} else {
			entry.SourceLabelKey = l.SourceKey.Label.Key
		}
		sk := configapi.SourceKind(l.SourceKind)
		entry.SourceKind = &sk
		labels = append(labels, entry)
	}
	return labels
}

func buildAdmissionFairSharing(admissionFairSharing kueue.AdmissionFairSharing) (*configapi.AdmissionFairSharing, error) {
	if admissionFairSharing.Configuration == "" {
		return nil, nil
	}
	result := &configapi.AdmissionFairSharing{}
	if admissionFairSharing.Configuration == kueue.AdmissionFairSharingConfigurationCustom {
		custom := admissionFairSharing.Custom
		if custom.UsageHalfLifeTimeSeconds > 0 {
			result.UsageHalfLifeTime = v1.Duration{Duration: time.Duration(custom.UsageHalfLifeTimeSeconds) * time.Second}
		}
		if custom.UsageSamplingIntervalSeconds > 0 {
			result.UsageSamplingInterval = v1.Duration{Duration: time.Duration(custom.UsageSamplingIntervalSeconds) * time.Second}
		}
		resourceWeights := make(map[corev1.ResourceName]float64, len(custom.ResourceWeights))
		for _, entry := range custom.ResourceWeights {
			f, err := strconv.ParseFloat(entry.Weight, 64)
			if err != nil {
				return nil, fmt.Errorf("failed to parse resource weight for resource %s: %w", entry.Name, err)
			}
			resourceWeights[corev1.ResourceName(entry.Name)] = f
		}
		result.ResourceWeights = resourceWeights
	} else {
		result.UsageHalfLifeTime = v1.Duration{Duration: time.Duration(30) * time.Minute}
	}
	return result, nil
}

func defaultKueueConfigurationTemplate(namespace string, kueueCfg kueue.KueueConfiguration, gvrToKind map[string]string, draAPIsAvailable, draConsumableCapacityEnabled bool, tlsOpts *configapi.TLSOptions) (*configapi.Configuration, error) {
	admissionFairSharing, err := buildAdmissionFairSharing(kueueCfg.AdmissionFairSharing)
	if err != nil {
		return nil, fmt.Errorf("failed to build admission fair sharing: %w", err)
	}
	customMetricLabels := buildControllerMetrics(kueueCfg.ControllerManager)
	return &configapi.Configuration{
		TypeMeta: v1.TypeMeta{
			Kind:       "Configuration",
			APIVersion: "config.kueue.x-k8s.io/v1beta2",
		},
		Namespace: ptr.To(namespace),
		ControllerManager: configapi.ControllerManager{
			Health: configapi.ControllerHealth{
				HealthProbeBindAddress: ":8081",
			},
			Metrics: configapi.ControllerMetrics{
				BindAddress:                 ":8443",
				EnableClusterQueueResources: true,
				CustomLabels:                customMetricLabels,
			},
			Webhook: configapi.ControllerWebhook{
				Port: ptr.To(9443),
			},
			Controller: &configapi.ControllerConfigurationSpec{
				GroupKindConcurrency: map[string]int{
					"Job.batch":                     5,
					"Pod":                           5,
					"Workload.kueue.x-k8s.io":       5,
					"LocalQueue.kueue.x-k8s.io":     1,
					"ClusterQueue.kueue.x-k8s.io":   1,
					"ResourceFlavor.kueue.x-k8s.io": 1,
				},
			},
			// Durations recommended by OCP, taken from https://github.com/openshift/enhancements/blob/0f916a52af1a6fbdab0c5b80ae0e66c7a27efb6a/CONVENTIONS.md#handling-kube-apiserver-disruption
			LeaderElection: &v1alpha1.LeaderElectionConfiguration{
				LeaderElect:   ptr.To(true),
				LeaseDuration: v1.Duration{Duration: 137 * time.Second},
				RenewDeadline: v1.Duration{Duration: 107 * time.Second},
				RetryPeriod:   v1.Duration{Duration: 26 * time.Second},
			},
			TLS: tlsOpts,
		},
		ClientConnection: &configapi.ClientConnection{
			QPS:   float32Ptr(50),
			Burst: int32Ptr(100),
		},
		Integrations: mapOperatorIntegrationsToKueue(&kueueCfg.Integrations),
		InternalCertManagement: &configapi.InternalCertManagement{
			Enable: ptr.To(false),
		},
		ManagedJobsNamespaceSelector: &v1.LabelSelector{
			MatchLabels: map[string]string{"kueue.openshift.io/managed": "true"},
		},
		ManageJobsWithoutQueueName: buildManagedJobsWithoutQueueName(kueueCfg.WorkloadManagement),
		WaitForPodsReady:           buildWaitForPodsReady(kueueCfg.GangScheduling),
		FairSharing:                buildFairSharing(kueueCfg.Preemption),
		Resources:                  buildResources(kueueCfg.Resources, draAPIsAvailable, draConsumableCapacityEnabled),
		FeatureGates:               buildFeatureGates(kueueCfg, draAPIsAvailable, draConsumableCapacityEnabled),
		MultiKueue:                 mapOperatorMultiKueueToKueue(kueueCfg.MultiKueue, gvrToKind),
		AdmissionFairSharing:       admissionFairSharing,
	}, nil
}

func float32Ptr(f float32) *float32 {
	return &f
}

func int32Ptr(i int32) *int32 {
	return &i
}
