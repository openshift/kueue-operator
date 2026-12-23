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
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	configapi "sigs.k8s.io/kueue/apis/config/v1beta2"
	"sigs.k8s.io/yaml"

	kueue "github.com/openshift/kueue-operator/pkg/apis/kueueoperator/v1"
)

func TestBuildConfigMap(t *testing.T) {
	testCases := map[string]struct {
		configuration                kueue.KueueConfiguration
		gvrToKind                    map[string]string
		draAPIsAvailable             *bool // nil means available for existing test cases.
		draConsumableCapacityEnabled bool
		tlsOpts                      *configapi.TLSOptions
		wantCfgMap                   *corev1.ConfigMap
		wantErr                      error
	}{
		"batch job example": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"custom metric labels": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				ControllerManager: kueue.ControllerManager{
					Metrics: kueue.ControllerMetrics{
						CustomLabels: []kueue.ControllerMetricsCustomLabel{
							{
								Name:       "tenant_id",
								SourceKind: kueue.SourceKindLocalQueue,
								SourceKey: kueue.SourceKey{
									SourceType: kueue.SourceAnnotation,
									Annotation: kueue.SourceKeyAnnotation{Key: "foo.openshift.io/tenant"},
								},
							},
							{
								Name:       "tenant_id2",
								SourceKind: kueue.SourceKindClusterQueue,
								SourceKey: kueue.SourceKey{
									SourceType: kueue.SourceLabel,
									Label:      kueue.SourceKeyLabel{Key: "foo.openshift.io/tenant"},
								},
							},
							{
								Name:       "environment",
								SourceKind: kueue.SourceKindClusterQueue,
								SourceKey: kueue.SourceKey{
									SourceType: kueue.SourceLabel,
									Label:      kueue.SourceKeyLabel{Key: "environment"},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  customLabels:
  - name: tenant_id
    sourceAnnotationKey: foo.openshift.io/tenant
    sourceKind: LocalQueue
  - name: tenant_id2
    sourceKind: ClusterQueue
    sourceLabelKey: foo.openshift.io/tenant
  - name: environment
    sourceKind: ClusterQueue
    sourceLabelKey: environment
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"rhoai example": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationRayJob, kueue.KueueIntegrationRayCluster, kueue.KueueIntegrationPyTorchJob},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionParallel,
					},
				},
				Preemption: kueue.Preemption{PreemptionPolicy: kueue.PreemptionStrategyClassical},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - ray.io/rayjob
  - ray.io/raycluster
  - kubeflow.org/pytorchjob
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"serving workloads": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationDeployment, kueue.KueueIntegrationPod, kueue.KueueIntegrationStatefulSet, kueue.KueueIntegrationAppWrapper, kueue.KueueIntegrationLeaderWorkerSet},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - deployment
  - pod
  - statefulset
  - workload.codeflare.dev/appwrapper
  - leaderworkerset.x-k8s.io/leaderworkerset
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"sequential gang admission": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationDeployment, kueue.KueueIntegrationPod, kueue.KueueIntegrationStatefulSet, kueue.KueueIntegrationAppWrapper, kueue.KueueIntegrationLeaderWorkerSet},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionSequential,
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - deployment
  - pod
  - statefulset
  - workload.codeflare.dev/appwrapper
  - leaderworkerset.x-k8s.io/leaderworkerset
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: true
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with custom timeout": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission:      kueue.GangSchedulingWorkloadAdmissionParallel,
						TimeoutSeconds: 600,
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  timeout: 10m0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with retry limit requeuing strategy": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionParallel,
						RequeuingStrategy: kueue.RequeuingStrategy{
							RetryLimit: 5,
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  requeuingStrategy:
    backoffLimitCount: 5
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with time reference requeuing strategy": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionParallel,
						RequeuingStrategy: kueue.RequeuingStrategy{
							TimeReference: kueue.CreationTimestamp,
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  requeuingStrategy:
    timestamp: Creation
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with requeuing strategy without retry limit": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionParallel,
						RequeuingStrategy: kueue.RequeuingStrategy{
							BackoffBaseSeconds: 120,
							BackoffMaxSeconds:  7200,
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  requeuingStrategy:
    backoffBaseSeconds: 120
    backoffMaxSeconds: 7200
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with max backoff requeuing strategy": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionParallel,
						RequeuingStrategy: kueue.RequeuingStrategy{
							BackoffMaxSeconds: 7200,
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  requeuingStrategy:
    backoffMaxSeconds: 7200
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with requeuing strategy and recovery timeout": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission:              kueue.GangSchedulingWorkloadAdmissionParallel,
						RecoveryTimeoutSeconds: ptr.To(int32(1800)),
						RequeuingStrategy: kueue.RequeuingStrategy{
							TimeReference:      kueue.EvictionTimestamp,
							RetryLimit:         5,
							BackoffBaseSeconds: 120,
							BackoffMaxSeconds:  7200,
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  recoveryTimeout: 30m0s
  requeuingStrategy:
    backoffBaseSeconds: 120
    backoffLimitCount: 5
    backoffMaxSeconds: 7200
    timestamp: Eviction
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with recovery timeout disabled": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission:              kueue.GangSchedulingWorkloadAdmissionParallel,
						RecoveryTimeoutSeconds: ptr.To(int32(0)),
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  recoveryTimeout: 0s
  timeout: 0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission disabled": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyNone,
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  WorkloadLevelWaitForPodsReady: false
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
waitForPodsReady:
  blockAdmission: false
  timeout: 8760h0m0s
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"gang scheduling admission with defaults": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationPod},
				},
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkloadDefaults,
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - pod
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"spark application": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationSparkApplication},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  SparkApplicationIntegration: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - sparkoperator.k8s.io/sparkapplication
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"disaggregated set": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationDisaggregatedSet},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  DisaggregatedSetIntegration: true
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - disaggregatedset.x-k8s.io/disaggregatedset
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"disaggregated set and spark application": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationDisaggregatedSet, kueue.KueueIntegrationSparkApplication},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  DisaggregatedSetIntegration: true
  PriorityBoost: true
  SparkApplicationIntegration: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - disaggregatedset.x-k8s.io/disaggregatedset
  - sparkoperator.k8s.io/sparkapplication
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra with device class mappings": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "example.com/gpus",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com", "gpu-large.example.com"},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    - gpu-large.example.com
    name: example.com/gpus
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra with device class mappings when DRA API is unavailable": {
			draAPIsAvailable: ptr.To(false),
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "example.com/gpus",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com", "gpu-large.example.com"},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  KueueDRAIntegration: false
  KueueDRAIntegrationConsumableCapacity: false
  KueueDRAIntegrationExtendedResource: false
  KueueDRAIntegrationPartitionableDevices: false
  KueueDRAIntegrationPrioritizedList: false
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
		},
		"dra with capacity source": {
			draConsumableCapacityEnabled: true,
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "gpu.memory",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "memory",
										Driver: "gpu.example.com",
										DeviceSelector: kueue.DeviceSelector{
											Type: kueue.DeviceSelectorTypeCEL,
											CEL:  kueue.CELDeviceSelector{Expression: "device.driver == 'gpu.example.com'"},
										},
									},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  KueueDRAIntegrationConsumableCapacity: true
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    name: gpu.memory
    sources:
    - capacity:
        deviceSelector:
          cel:
            expression: device.driver == 'gpu.example.com'
        driver: gpu.example.com
        name: memory
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra with multiple mappings each with one capacity source": {
			draConsumableCapacityEnabled: true,
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "gpu.memory",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "memory",
										Driver: "gpu.example.com",
										DeviceSelector: kueue.DeviceSelector{
											Type: kueue.DeviceSelectorTypeCEL,
											CEL:  kueue.CELDeviceSelector{Expression: "device.driver == 'gpu.example.com'"},
										},
									},
								},
							},
						},
						{
							Name:             "gpu.compute",
							DeviceClassNames: []kueue.DeviceClassName{"gpu-compute.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "compute",
										Driver: "gpu-compute.example.com",
										DeviceSelector: kueue.DeviceSelector{
											Type: kueue.DeviceSelectorTypeCEL,
											CEL:  kueue.CELDeviceSelector{Expression: "device.driver == 'gpu-compute.example.com'"},
										},
									},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  KueueDRAIntegrationConsumableCapacity: true
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    name: gpu.memory
    sources:
    - capacity:
        deviceSelector:
          cel:
            expression: device.driver == 'gpu.example.com'
        driver: gpu.example.com
        name: memory
  - deviceClassNames:
    - gpu-compute.example.com
    name: gpu.compute
    sources:
    - capacity:
        deviceSelector:
          cel:
            expression: device.driver == 'gpu-compute.example.com'
        driver: gpu-compute.example.com
        name: compute
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra with one DeviceClass mapped to multiple capacity dimensions": {
			draConsumableCapacityEnabled: true,
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "gpu.memory",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "memory",
										Driver: "gpu.example.com",
										DeviceSelector: kueue.DeviceSelector{
											Type: kueue.DeviceSelectorTypeCEL,
											CEL:  kueue.CELDeviceSelector{Expression: "device.driver == 'gpu.example.com'"},
										},
									},
								},
							},
						},
						{
							Name:             "gpu.compute",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "compute",
										Driver: "gpu.example.com",
										DeviceSelector: kueue.DeviceSelector{
											Type: kueue.DeviceSelectorTypeCEL,
											CEL:  kueue.CELDeviceSelector{Expression: "device.driver == 'gpu.example.com'"},
										},
									},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  KueueDRAIntegrationConsumableCapacity: true
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    name: gpu.memory
    sources:
    - capacity:
        deviceSelector:
          cel:
            expression: device.driver == 'gpu.example.com'
        driver: gpu.example.com
        name: memory
  - deviceClassNames:
    - gpu.example.com
    name: gpu.compute
    sources:
    - capacity:
        deviceSelector:
          cel:
            expression: device.driver == 'gpu.example.com'
        driver: gpu.example.com
        name: compute
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra capacity source skipped when gate disabled": {
			draConsumableCapacityEnabled: false,
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "gpu.memory",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "memory",
										Driver: "gpu.example.com",
									},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    name: gpu.memory
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra multiple dimensions for one DeviceClass collapse to one mapping when gate disabled": {
			draConsumableCapacityEnabled: false,
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "gpu.memory",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "memory",
										Driver: "gpu.example.com",
									},
								},
							},
						},
						{
							Name:             "gpu.compute",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "compute",
										Driver: "gpu.example.com",
									},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    name: gpu.memory
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"dra shared DeviceClass trimmed from a later mapping when gate disabled": {
			draConsumableCapacityEnabled: false,
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						{
							Name:             "gpu.memory",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "memory",
										Driver: "gpu.example.com",
									},
								},
							},
						},
						{
							Name:             "gpu.compute",
							DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com", "gpu-large.example.com"},
							Sources: []kueue.DeviceClassSourceConfig{
								{
									Type: kueue.DeviceClassSourceTypeCapacity,
									Capacity: kueue.DeviceClassCapacitySource{
										Name:   "compute",
										Driver: "gpu.example.com",
									},
								},
							},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
resources:
  deviceClassMappings:
  - deviceClassNames:
    - gpu.example.com
    name: gpu.memory
  - deviceClassNames:
    - gpu-large.example.com
    name: gpu.compute
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"multikueue with external frameworks": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				MultiKueue: &kueue.MultiKueue{
					ExternalFrameworks: []kueue.ExternalFramework{
						{
							Group:    "example.com",
							Version:  "v1",
							Resource: "customjobs",
						},
						{
							Group:    "test.io",
							Version:  "v1alpha1",
							Resource: "myworkloads",
						}},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  ShortWorkloadNames: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
multiKueue:
  externalFrameworks:
  - name: customjobs.v1.example.com
  - name: myworkloads.v1alpha1.test.io
  gcInterval: null
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"with Intermediate TLS profile (default when TLSSecurityProfile is not specified)": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
			},
			tlsOpts: &configapi.TLSOptions{
				MinVersion: "VersionTLS12",
				CipherSuites: []string{
					"TLS_AES_128_GCM_SHA256",
					"TLS_AES_256_GCM_SHA384",
					"TLS_CHACHA20_POLY1305_SHA256",
					"TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256",
					"TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256",
					"TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384",
					"TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384",
					"TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256",
					"TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256",
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
tls:
  cipherSuites:
  - TLS_AES_128_GCM_SHA256
  - TLS_AES_256_GCM_SHA384
  - TLS_CHACHA20_POLY1305_SHA256
  - TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256
  - TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256
  - TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384
  - TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384
  - TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256
  - TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256
  minVersion: VersionTLS12
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"with Modern TLS profile (TLS 1.3, no cipher suites)": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
			},
			tlsOpts: &configapi.TLSOptions{
				MinVersion: "VersionTLS13",
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
tls:
  minVersion: VersionTLS13
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"with TLS curve preferences": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
			},
			tlsOpts: &configapi.TLSOptions{
				MinVersion:       "VersionTLS12",
				CurvePreferences: []int32{4588, 29, 23, 24},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
tls:
  curvePreferences:
  - 4588
  - 29
  - 23
  - 24
  minVersion: VersionTLS12
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"multikueue with external frameworks and gvr mapping": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				MultiKueue: &kueue.MultiKueue{
					ExternalFrameworks: []kueue.ExternalFramework{
						{
							Group:    "example.com",
							Version:  "v1",
							Resource: "customjobs",
						},
						{
							Group:    "test.io",
							Version:  "v1alpha1",
							Resource: "myworkloads",
						}},
				},
			},
			gvrToKind: map[string]string{
				"example.com/v1/customjobs": "CustomJob",
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  ShortWorkloadNames: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
multiKueue:
  externalFrameworks:
  - name: CustomJob.v1.example.com
  - name: myworkloads.v1alpha1.test.io
  gcInterval: null
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"integration external frameworks enables short workload names": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
					ExternalFrameworks: []kueue.ExternalFramework{
						{
							Group:    "tekton.dev",
							Version:  "v1",
							Resource: "pipelineruns",
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  ShortWorkloadNames: true
health:
  healthProbeBindAddress: :8081
integrations:
  externalFrameworks:
  - pipelineruns.v1.tekton.dev
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"spark and ray integration": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationSparkApplication, kueue.KueueIntegrationRayJob},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
  SparkApplicationIntegration: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - sparkoperator.k8s.io/sparkapplication
  - ray.io/rayjob
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"Admission Fair Sharing with Default configuration": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				AdmissionFairSharing: kueue.AdmissionFairSharing{
					Configuration: kueue.AdmissionFairSharingConfigurationDefault,
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					"controller_manager_config.yaml": `admissionFairSharing:
  usageHalfLifeTime: 30m0s
  usageSamplingInterval: 0s
apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
		"Admission Fair Sharing with usageHalfLifeTime, usageSamplingInterval and resourceWeights set": {
			configuration: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob},
				},
				AdmissionFairSharing: kueue.AdmissionFairSharing{
					Configuration: kueue.AdmissionFairSharingConfigurationCustom,
					Custom: kueue.AdmissionFairSharingCustom{
						UsageHalfLifeTimeSeconds:     10,
						UsageSamplingIntervalSeconds: 5,
						ResourceWeights: []kueue.ResourceWeight{
							{Name: string(corev1.ResourceCPU), Weight: "+0.5"},
							{Name: string(corev1.ResourceMemory), Weight: "2.0"},
						},
					},
				},
			},
			wantCfgMap: &corev1.ConfigMap{
				Data: map[string]string{
					controllerManagerConfigYaml: `admissionFairSharing:
  resourceWeights:
    cpu: 0.5
    memory: 2
  usageHalfLifeTime: 10s
  usageSamplingInterval: 5s
apiVersion: config.kueue.x-k8s.io/v1beta2
clientConnection:
  burst: 100
  qps: 50
controller:
  groupKindConcurrency:
    ClusterQueue.kueue.x-k8s.io: 1
    Job.batch: 5
    LocalQueue.kueue.x-k8s.io: 1
    Pod: 5
    ResourceFlavor.kueue.x-k8s.io: 1
    Workload.kueue.x-k8s.io: 5
featureGates:
  PriorityBoost: true
health:
  healthProbeBindAddress: :8081
integrations:
  frameworks:
  - batch/job
internalCertManagement:
  enable: false
kind: Configuration
leaderElection:
  leaderElect: true
  leaseDuration: 2m17s
  renewDeadline: 1m47s
  resourceLock: ""
  resourceName: ""
  resourceNamespace: ""
  retryPeriod: 26s
manageJobsWithoutQueueName: false
managedJobsNamespaceSelector:
  matchLabels:
    kueue.openshift.io/managed: "true"
metrics:
  bindAddress: :8443
  enableClusterQueueResources: true
namespace: test
webhook:
  port: 9443
`,
				},
			},
			wantErr: nil,
		},
	}

	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			got, err := BuildConfigMap("test", tc.configuration, tc.gvrToKind,
				ptr.Deref(tc.draAPIsAvailable, true), tc.draConsumableCapacityEnabled, tc.tlsOpts)
			if err != nil && tc.wantErr == nil {
				t.Fatalf("Unexpected error: want=%v, got=%v", tc.wantErr, err)
			}
			if diff := cmp.Diff(got.Data[controllerManagerConfigYaml], tc.wantCfgMap.Data[controllerManagerConfigYaml]); len(diff) != 0 {
				t.Errorf("Unexpected buckets (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestBuildConfigMapWorkloadLevelWaitForPodsReady(t *testing.T) {
	testCases := []struct {
		name                 string
		configuration        kueue.KueueConfiguration
		wantFeatureGate      *bool
		wantWaitForPodsReady bool
		wantMaxTimeout       *metav1.Duration
	}{
		{
			name: "omitted gangScheduling follows the upstream feature gate default",
		},
		{
			name: "empty policy follows the upstream feature gate default",
			configuration: kueue.KueueConfiguration{
				GangScheduling: kueue.GangScheduling{Policy: ""},
			},
		},
		{
			name: "ByWorkload enables the feature gate without a max timeout",
			configuration: kueue.KueueConfiguration{
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission: kueue.GangSchedulingWorkloadAdmissionParallel,
					},
				},
			},
			wantFeatureGate:      ptr.To(true),
			wantWaitForPodsReady: true,
		},
		{
			name: "ByWorkload with max timeout on workload",
			configuration: kueue.KueueConfiguration{
				GangScheduling: kueue.GangScheduling{
					Policy: kueue.GangSchedulingPolicyByWorkload,
					ByWorkload: &kueue.ByWorkload{
						Admission:                   kueue.GangSchedulingWorkloadAdmissionParallel,
						MaxTimeoutOnWorkloadSeconds: 3600,
					},
				},
			},
			wantFeatureGate:      ptr.To(true),
			wantWaitForPodsReady: true,
			wantMaxTimeout:       &metav1.Duration{Duration: time.Hour},
		},
		{
			name: "ByWorkloadDefaults without max timeout on workload",
			configuration: kueue.KueueConfiguration{
				GangScheduling: kueue.GangScheduling{Policy: kueue.GangSchedulingPolicyByWorkloadDefaults},
			},
		},
		{
			name: "None without workload-level wait-for-pods-ready",
			configuration: kueue.KueueConfiguration{
				GangScheduling: kueue.GangScheduling{Policy: kueue.GangSchedulingPolicyNone},
			},
			wantFeatureGate:      ptr.To(false),
			wantWaitForPodsReady: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			operatorCfg := tc.configuration
			operatorCfg.Integrations.Frameworks = []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob}
			cfgMap, err := BuildConfigMap("test", operatorCfg, nil, false, false, nil)
			if err != nil {
				t.Fatalf("BuildConfigMap() error: %v", err)
			}

			var cfg configapi.Configuration
			if err := yaml.Unmarshal([]byte(cfgMap.Data[controllerManagerConfigYaml]), &cfg); err != nil {
				t.Fatalf("unmarshal controller config: %v", err)
			}
			var gotFeatureGate *bool
			if value, present := cfg.FeatureGates["WorkloadLevelWaitForPodsReady"]; present {
				gotFeatureGate = ptr.To(value)
			}
			if diff := cmp.Diff(tc.wantFeatureGate, gotFeatureGate); diff != "" {
				t.Errorf("WorkloadLevelWaitForPodsReady mismatch (-want +got):\n%s", diff)
			}
			if got := cfg.WaitForPodsReady != nil; got != tc.wantWaitForPodsReady {
				t.Fatalf("waitForPodsReady present: got %t, want %t", got, tc.wantWaitForPodsReady)
			}
			var gotMaxTimeout *metav1.Duration
			if cfg.WaitForPodsReady != nil {
				gotMaxTimeout = cfg.WaitForPodsReady.MaxTimeoutOnWorkload
			}
			if diff := cmp.Diff(tc.wantMaxTimeout, gotMaxTimeout); diff != "" {
				t.Errorf("maxTimeoutOnWorkload mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestBuildFeatureGatesForDRASources(t *testing.T) {
	const consumableCapacityGate = "KueueDRAIntegrationConsumableCapacity"

	capacityResources := kueue.Resources{DeviceClassMappings: []kueue.DeviceClassMapping{{Sources: []kueue.DeviceClassSourceConfig{{Type: kueue.DeviceClassSourceTypeCapacity}}}}}
	noSourceResources := kueue.Resources{DeviceClassMappings: []kueue.DeviceClassMapping{{Name: "gpu.memory"}}}

	testCases := map[string]struct {
		kueueCfg                     kueue.KueueConfiguration
		draConsumableCapacityEnabled bool
		want                         map[string]bool
	}{
		"capacity source enables consumable capacity gate": {
			kueueCfg:                     kueue.KueueConfiguration{Resources: capacityResources},
			draConsumableCapacityEnabled: true,
			want: map[string]bool{
				consumableCapacityGate: true,
				"PriorityBoost":        true,
			},
		},
		"capacity source in a later mapping enables consumable capacity gate": {
			kueueCfg: kueue.KueueConfiguration{
				Resources: kueue.Resources{
					DeviceClassMappings: []kueue.DeviceClassMapping{
						noSourceResources.DeviceClassMappings[0],
						capacityResources.DeviceClassMappings[0],
					},
				},
			},
			draConsumableCapacityEnabled: true,
			want: map[string]bool{
				consumableCapacityGate: true,
				"PriorityBoost":        true,
			},
		},
		"mappings without sources enable no gate": {
			kueueCfg:                     kueue.KueueConfiguration{Resources: noSourceResources},
			draConsumableCapacityEnabled: true,
			want:                         map[string]bool{"PriorityBoost": true},
		},
		"capacity source does not enable gate when dependency is unavailable": {
			kueueCfg:                     kueue.KueueConfiguration{Resources: capacityResources},
			draConsumableCapacityEnabled: false,
			want:                         map[string]bool{"PriorityBoost": true},
		},
		"disaggregatedset framework enables disaggregatedset integration gate": {
			kueueCfg: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationBatchJob, kueue.KueueIntegrationDisaggregatedSet},
				},
			},
			want: map[string]bool{
				"DisaggregatedSetIntegration": true,
				"PriorityBoost":               true,
			},
		},
		"frameworks without disaggregatedset do not enable disaggregatedset integration gate": {
			kueueCfg: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationLeaderWorkerSet, kueue.KueueIntegrationPod},
				},
			},
			want: map[string]bool{"PriorityBoost": true},
		},
		"custom labels presence does not enable custom metrics labels gate": {
			kueueCfg: kueue.KueueConfiguration{
				ControllerManager: kueue.ControllerManager{
					Metrics: kueue.ControllerMetrics{
						CustomLabels: []kueue.ControllerMetricsCustomLabel{{Name: "label_0"}}},
				},
			},
			draConsumableCapacityEnabled: false,
			want:                         map[string]bool{"PriorityBoost": true},
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			got := buildFeatureGates(tc.kueueCfg, true, tc.draConsumableCapacityEnabled)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("unexpected feature gates (-want,+got):\n%s", diff)
			}
		})
	}
}

// TestBuildFeatureGatesDRAUnavailable verifies that when the DRA GA API
// (resource.k8s.io/v1 DeviceClass) is not available, the default-on DRA
// integration feature gate family is explicitly disabled so the operand does not
// crash-loop watching resource.k8s.io/v1 DeviceClass.
func TestBuildFeatureGatesDRAUnavailable(t *testing.T) {
	disabledDRAFamily := map[string]bool{
		"KueueDRAIntegration":                     false,
		"KueueDRAIntegrationExtendedResource":     false,
		"KueueDRAIntegrationPartitionableDevices": false,
		"KueueDRAIntegrationConsumableCapacity":   false,
		"KueueDRAIntegrationPrioritizedList":      false,
		"PriorityBoost":                           true,
	}

	testCases := map[string]struct {
		kueueCfg kueue.KueueConfiguration
		want     map[string]bool
	}{
		"disables the DRA gate family when no other gates are set": {
			kueueCfg: kueue.KueueConfiguration{},
			want:     disabledDRAFamily,
		},
		"disables the DRA gate family even when capacity sources are configured": {
			kueueCfg: kueue.KueueConfiguration{
				Resources: kueue.Resources{DeviceClassMappings: []kueue.DeviceClassMapping{
					{Sources: []kueue.DeviceClassSourceConfig{{Type: kueue.DeviceClassSourceTypeCapacity}}},
				}},
			},
			want: disabledDRAFamily,
		},
		"disables the DRA gate family alongside unrelated enabled gates": {
			kueueCfg: kueue.KueueConfiguration{
				Integrations: kueue.Integrations{
					Frameworks: []kueue.KueueIntegration{kueue.KueueIntegrationDisaggregatedSet},
				},
			},
			want: map[string]bool{
				"DisaggregatedSetIntegration":             true,
				"PriorityBoost":                           true,
				"KueueDRAIntegration":                     false,
				"KueueDRAIntegrationExtendedResource":     false,
				"KueueDRAIntegrationPartitionableDevices": false,
				"KueueDRAIntegrationConsumableCapacity":   false,
				"KueueDRAIntegrationPrioritizedList":      false,
			},
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			// draConsumableCapacityEnabled can never be true when the DRA APIs are
			// unavailable, so it is always false here.
			got := buildFeatureGates(tc.kueueCfg, false, false)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("unexpected feature gates (-want,+got):\n%s", diff)
			}
		})
	}
}

// TestBuildResourcesDRAAvailability verifies that deviceClassMappings are dropped
// from the rendered configuration when the DRA GA API is unavailable, and rendered
// otherwise.
func TestBuildResourcesDRAAvailability(t *testing.T) {
	withMappings := kueue.Resources{DeviceClassMappings: []kueue.DeviceClassMapping{
		{Name: "gpu.memory", DeviceClassNames: []kueue.DeviceClassName{"gpu.example.com"}},
	}}

	t.Run("drops mappings when DRA APIs are unavailable", func(t *testing.T) {
		if got := buildResources(withMappings, false, false); got != nil {
			t.Fatalf("expected nil resources when DRA APIs are unavailable, got: %+v", got)
		}
	})

	t.Run("renders mappings when DRA APIs are available", func(t *testing.T) {
		got := buildResources(withMappings, true, false)
		if got == nil || len(got.DeviceClassMappings) != 1 {
			t.Fatalf("expected one device class mapping when DRA APIs are available, got: %+v", got)
		}
	})

	t.Run("returns nil when there are no mappings", func(t *testing.T) {
		if got := buildResources(kueue.Resources{}, true, false); got != nil {
			t.Fatalf("expected nil resources when there are no mappings, got: %+v", got)
		}
	})
}
