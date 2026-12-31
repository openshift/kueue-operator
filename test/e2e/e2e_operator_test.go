/*
Copyright 2025.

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

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	operatorv1 "github.com/openshift/api/operator/v1"
	ssv1 "github.com/openshift/kueue-operator/pkg/apis/kueueoperator/v1"
	kueueclient "github.com/openshift/kueue-operator/pkg/generated/clientset/versioned"
	"github.com/openshift/kueue-operator/test/e2e/testutils"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/types"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	kueuev1beta2 "sigs.k8s.io/kueue/apis/kueue/v1beta2"
	upstreamkueueclient "sigs.k8s.io/kueue/client-go/clientset/versioned"

	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/klog/v2"
	jobsetapi "sigs.k8s.io/jobset/api/jobset/v1alpha2"
	//+kubebuilder:scaffold:imports
)

func findOperatorPods(namespace string, list *corev1.PodList) []*corev1.Pod {
	pods := make([]*corev1.Pod, 0)
	for i := range list.Items {
		pod := &list.Items[i]
		if strings.HasPrefix(pod.Name, namespace+"-") {
			pods = append(pods, pod)
		}
	}
	return pods
}

func findKueuePods(list *corev1.PodList) []*corev1.Pod {
	pods := make([]*corev1.Pod, 0)
	for i := range list.Items {
		pod := &list.Items[i]
		if strings.HasPrefix(pod.Name, "kueue-controller-manager") {
			pods = append(pods, pod)
		}
	}
	return pods
}

var _ = Describe("Kueue Operator", Label("operator"), Ordered, ContinueOnFailure, func() {
	// AfterEach(func() {
	// 	Expect(kubeClient.CoreV1().Namespaces().Delete(context.TODO(), namespace, metav1.DeleteOptions{})).To(Succeed())
	// })
	When("installs", func() {
		JustAfterEach(func(ctx context.Context) {
			testutils.DumpKueueControllerManagerLogs(ctx, kubeClient, 500)
		})

		It("operator pods should be ready", func() {
			Eventually(func() error {
				ctx := context.TODO()
				podItems, err := kubeClient.CoreV1().Pods(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
				if err != nil {
					klog.Errorf("Unable to list pods: %v", err)
					return nil
				}
				for _, pod := range podItems.Items {
					if !strings.HasPrefix(pod.Name, testutils.OperatorNamespace+"-") {
						continue
					}
					klog.Infof("Checking pod: %v, phase: %v, deletionTS: %v\n", pod.Name, pod.Status.Phase, pod.GetDeletionTimestamp())
					if pod.Status.Phase == corev1.PodRunning && pod.GetDeletionTimestamp() == nil && pod.Status.ContainerStatuses[0].Ready {
						return nil
					}
				}
				return fmt.Errorf("pod is not ready")
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "operator pod failed to be ready")
		})
		It("kueue pods should be ready", func() {
			ctx := context.TODO()
			Eventually(func() error {
				podItems, err := kubeClient.CoreV1().Pods(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
				if err != nil {
					klog.Errorf("Unable to list pods: %v", err)
					return nil
				}
				for _, pod := range podItems.Items {
					if !strings.HasPrefix(pod.Name, "kueue-controller-manager") {
						continue
					}
					klog.Infof("Checking pod: %v, phase: %v, deletionTS: %v\n", pod.Name, pod.Status.Phase, pod.GetDeletionTimestamp())
					if pod.Status.Phase == corev1.PodRunning && pod.GetDeletionTimestamp() == nil && pod.Status.ContainerStatuses[0].Ready {
						return nil
					}
				}
				return fmt.Errorf("pod is not ready")
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue pod failed to be ready")
		})
	})

	When("installs", func() {
		JustAfterEach(func(ctx context.Context) {
			testutils.DumpKueueControllerManagerLogs(ctx, kubeClient, 500)
		})

		It("should set ReadyReplicas in operator status and handle degraded condition", func() {
			ctx := context.TODO()
			Eventually(func() error {
				kueueInstance, err := clients.KueueClient.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
				if err != nil {
					return fmt.Errorf("Unable to fetch Kueue instance: %v", err)
				}

				// Check ReadyReplicas is set correctly
				if kueueInstance.Status.ReadyReplicas == 0 {
					// If ReadyReplicas is 0, check if the operator properly reports degraded condition.
					for _, condition := range kueueInstance.Status.Conditions {
						if condition.Type == operatorv1.OperatorStatusTypeDegraded && condition.Status == operatorv1.ConditionTrue {
							if strings.Contains(condition.Message, "No replicas ready") {
								return nil
							}
						}
					}
					return fmt.Errorf("operator status ReadyReplicas is 0 but Degraded condition is not True or message does not match expected pattern")
				}

				// If ReadyReplicas is non-zero, verify it matches deployment status.
				deployment, err := kubeClient.AppsV1().Deployments(testutils.OperatorNamespace).Get(ctx, "kueue-controller-manager", metav1.GetOptions{})
				if err != nil {
					return fmt.Errorf("Unable to fetch deployment: %v", err)
				}

				if kueueInstance.Status.ReadyReplicas != deployment.Status.ReadyReplicas {
					return fmt.Errorf("operator status ReadyReplicas (%d) does not match deployment ReadyReplicas (%d)",
						kueueInstance.Status.ReadyReplicas, deployment.Status.ReadyReplicas)
				}

				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "ReadyReplicas not properly set or degraded condition not handled")
		})

		It("kueue operator deployment should contain priority class", func() {
			ctx := context.TODO()
			Eventually(func() error {
				operatorDeployment, err := kubeClient.AppsV1().Deployments(testutils.OperatorNamespace).Get(ctx, "openshift-kueue-operator", metav1.GetOptions{})
				if err != nil {
					return err
				}
				if operatorDeployment.Spec.Template.Spec.PriorityClassName != "system-cluster-critical" {
					return fmt.Errorf("Operator deployment does not have priority class system-cluster-critical")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Unexpected priority class")
		})

		It("kueue deployment should contain priority class and have no resource limits set", func() {
			ctx := context.TODO()

			Eventually(func() error {
				managerDeployment, err := kubeClient.AppsV1().Deployments(testutils.OperatorNamespace).Get(ctx, "kueue-controller-manager", metav1.GetOptions{})
				if err != nil {
					return err
				}
				if managerDeployment.Spec.Template.Spec.PriorityClassName != "system-cluster-critical" {
					return fmt.Errorf("kueue-controller-manager does not have priority class system-cluster-critical")
				}
				if len(managerDeployment.Spec.Template.Spec.Containers[0].Resources.Limits) > 0 {
					return fmt.Errorf("kueue-controller-manager shouldn't set resources limits")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Unexpected kueue-controller-manager spec")
		})

		It("Verifying that no v1alpha Kueue CRDs are installed", func() {
			Eventually(func() error {
				ctx := context.TODO()
				crdList, err := clients.APIExtClient.CustomResourceDefinitions().List(ctx, metav1.ListOptions{})
				if err != nil {
					klog.Errorf("Failed to list CRDs: %v", err)
					return err
				}

				var kueueCRDs []apiextensionsv1.CustomResourceDefinition

				for _, crd := range crdList.Items {
					if strings.Contains(crd.Name, "kueue") {
						if crd.Name != "kueue.openshift.io" {
							kueueCRDs = append(kueueCRDs, crd)
						}
					}
				}

				if len(kueueCRDs) == 0 {
					return fmt.Errorf("no kueue CRDs found")
				}

				for _, crd := range kueueCRDs {
					for _, version := range crd.Spec.Versions {
						if strings.HasPrefix(version.Name, "v1alpha") {
							return fmt.Errorf("unexpected v1alpha CRD installed: %s", crd.Name)
						}
					}
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Unexpected v1alpha CRD is installed")
		})

		It("verify webhook readiness", func() {
			ctx := context.TODO()
			Eventually(func() error {
				endpointSlices, err := kubeClient.DiscoveryV1().EndpointSlices(testutils.OperatorNamespace).List(
					ctx,
					metav1.ListOptions{
						LabelSelector: "kubernetes.io/service-name=kueue-webhook-service",
					},
				)
				if err != nil {
					return err
				}
				if len(endpointSlices.Items) == 0 {
					return fmt.Errorf("webhook service has no endpointslices")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "webhook service is not ready")

			Eventually(func() error {
				endpointSlices, err := kubeClient.DiscoveryV1().EndpointSlices(testutils.OperatorNamespace).List(
					ctx,
					metav1.ListOptions{
						LabelSelector: "kubernetes.io/service-name=kueue-webhook-service",
					},
				)
				if err != nil {
					return err
				}
				// Check if there are any ready endpoints
				hasReadyEndpoint := false
				for _, slice := range endpointSlices.Items {
					for _, endpoint := range slice.Endpoints {
						if endpoint.Conditions.Ready != nil && *endpoint.Conditions.Ready {
							hasReadyEndpoint = true
							break
						}
					}
					if hasReadyEndpoint {
						break
					}
				}
				if !hasReadyEndpoint {
					return fmt.Errorf("webhook service has no ready endpoints")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "webhook endpoints not ready")

			Eventually(func() error {
				// Validate validating webhook configuration
				vwh, err := kubeClient.AdmissionregistrationV1().ValidatingWebhookConfigurations().Get(
					ctx,
					"kueue-validating-webhook-configuration",
					metav1.GetOptions{},
				)
				Expect(err).NotTo(HaveOccurred(), "Failed to get validating webhook configuration")
				Expect(vwh.Name).To(Equal("kueue-validating-webhook-configuration"))

				// Validate mutating webhook configuration
				mwh, err := kubeClient.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(
					ctx,
					"kueue-mutating-webhook-configuration",
					metav1.GetOptions{},
				)
				Expect(err).NotTo(HaveOccurred(), "Failed to get mutating webhook configuration")
				Expect(mwh.Name).To(Equal("kueue-mutating-webhook-configuration"))

				return err
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "webhook configurations are not ready")
		})

		It("configures mutating webhook reinvocation for supported workload resources", func(ctx context.Context) {
			expectedResources := []string{
				"jobs",
				"jobsets",
				"deployments",
				"pods",
				"statefulsets",
				"leaderworkersets",
			}

			Eventually(func() error {
				configuration, err := kubeClient.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(
					ctx,
					"kueue-mutating-webhook-configuration",
					metav1.GetOptions{},
				)
				if err != nil {
					return err
				}

				for _, resource := range expectedResources {
					found := false
					for _, webhook := range configuration.Webhooks {
						for _, rule := range webhook.Rules {
							if !slices.Contains(rule.Resources, resource) {
								continue
							}
							found = true
							if webhook.ReinvocationPolicy == nil {
								return fmt.Errorf("mutating webhook %q for resource %q has no reinvocation policy", webhook.Name, resource)
							}
							if *webhook.ReinvocationPolicy != admissionregistrationv1.IfNeededReinvocationPolicy {
								return fmt.Errorf("mutating webhook %q for resource %q has reinvocation policy %q, want %q", webhook.Name, resource, *webhook.ReinvocationPolicy, admissionregistrationv1.IfNeededReinvocationPolicy)
							}
						}
					}
					if !found {
						return fmt.Errorf("no mutating webhook found for resource %q", resource)
					}
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())
		})

		It("verify that deny-all network policy is present", func() {
			// Skip this test if not running on OpenShift
			_, err := kubeClient.Discovery().ServerResourcesForGroupVersion("route.openshift.io/v1")
			if err != nil {
				Skip("Skipping deny-all network policy test - not running on OpenShift")
			}

			Eventually(func() error {
				const (
					denyLabelKey   = "app.openshift.io/name"
					denyLabelValue = "kueue"
				)

				deny, err := kubeClient.NetworkingV1().NetworkPolicies(testutils.OperatorNamespace).Get(
					context.Background(),
					"kueue-deny-all",
					metav1.GetOptions{},
				)
				if err != nil {
					return err // retry
				}

				// deny-all policy should prohibit all traffic
				// (ingress and egress) for pods that has the
				// label 'app.openshift.io/name: kueue'
				Expect(deny.Spec.PodSelector.MatchLabels).To(Equal(map[string]string{denyLabelKey: denyLabelValue}))
				Expect(deny.Spec.Ingress).To(BeEmpty())
				Expect(deny.Spec.Egress).To(BeEmpty())
				Expect(deny.Spec.PolicyTypes).To(Equal([]networkingv1.PolicyType{
					networkingv1.PolicyTypeIngress,
					networkingv1.PolicyTypeEgress,
				}))

				// make sure that both our operator pod and the
				// operand pod have the right label
				pods, err := kubeClient.CoreV1().Pods(testutils.OperatorNamespace).List(context.Background(), metav1.ListOptions{})
				if err != nil {
					return err // retry
				}

				operatorPods := findOperatorPods(testutils.OperatorNamespace, pods)
				Expect(len(operatorPods)).To(BeNumerically(">=", 1), "no operator pod seen")
				kueuePods := findKueuePods(pods)
				Expect(len(kueuePods)).To(BeNumerically(">=", 1), "no kueue pod seen")

				for _, pod := range append(operatorPods, kueuePods...) {
					Expect(pod.Labels).To(HaveKeyWithValue(denyLabelKey, denyLabelValue))
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "network policy has not been setup")
		})

		It("verify kueue-config-map is updated with operators configuration", func() {
			ctx := context.TODO()
			By("check if JobSet is present")
			Eventually(func() error {
				configMap, err := kubeClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
				Expect(err).NotTo(HaveOccurred(), "failed to get kueue-manager-config ConfigMap")

				configData, ok := configMap.Data["controller_manager_config.yaml"]
				Expect(ok).To(BeTrue(), "controller_manager_config.yaml key not found in ConfigMap")
				Expect(configData).To(ContainSubstring("jobset.x-k8s.io/jobset"), "jobset.x-k8s.io/jobset not found in integrations.frameworks")

				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue-manager-config does not have JobSet integration")

			By("check if LeaderWorkerSet is present")
			Eventually(func() error {
				configMap, err := kubeClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
				Expect(err).NotTo(HaveOccurred(), "failed to get kueue-manager-config ConfigMap")

				configData, ok := configMap.Data["controller_manager_config.yaml"]
				Expect(ok).To(BeTrue(), "controller_manager_config.yaml key not found in ConfigMap")
				Expect(configData).To(ContainSubstring("leaderworkerset.x-k8s.io/leaderworkerset"), "leaderworkerset.x-k8s.io/leaderworkerset not found in integrations.frameworks")

				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue-manager-config does not have LeaderWorkerSet integration")
		})
	})

	When("DRA deviceClassMappings are configured", func() {
		var draSupported bool
		var initialKueueInstance *ssv1.Kueue
		var initialConfigMapData string
		var configuredConfig ssv1.KueueConfiguration

		BeforeAll(func(ctx context.Context) {
			kueueInstance, err := clients.KueueClient.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")

			configMap, err := kubeClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch kueue-manager-config ConfigMap")
			initialKueueInstance = kueueInstance.DeepCopy()
			initialConfigMapData = configMap.Data["controller_manager_config.yaml"]

			configuredConfig = *kueueInstance.Spec.Config.DeepCopy()
			configuredConfig.Resources = ssv1.Resources{
				DeviceClassMappings: []ssv1.DeviceClassMapping{
					{
						Name:             "nvidia.com/gpu",
						DeviceClassNames: []ssv1.DeviceClassName{"gpu.nvidia.com"},
					},
				},
			}
			draSupported = testutils.IsDRASupported(kubeClient)
		})

		AfterAll(func(ctx context.Context) {
			if initialKueueInstance == nil {
				return
			}
			if draSupported {
				applyKueueConfig(ctx, initialKueueInstance.Spec.Config, kubeClient)
			} else {
				setKueueConfig(ctx, initialKueueInstance.Spec.Config)
				waitForRestoredController(ctx, initialConfigMapData)
			}
		})

		It("verify no DRA degraded condition when DRA APIs are available", func() {
			if !draSupported {
				Skip("DRA APIs (resource.k8s.io/v1) not available on this cluster")
			}
			ctx := context.TODO()
			applyKueueConfig(ctx, configuredConfig, kubeClient)
			Eventually(func() error {
				configMap, err := kubeClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
				if err != nil {
					return err
				}
				configData := configMap.Data["controller_manager_config.yaml"]
				if !strings.Contains(configData, "deviceClassMappings") {
					return fmt.Errorf("deviceClassMappings not found in configmap")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "deviceClassMappings should be present on supported cluster")

			kueueInstance, err := clients.KueueClient.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred())
			for _, condition := range kueueInstance.Status.Conditions {
				if condition.Type == operatorv1.OperatorStatusTypeDegraded && condition.Status == operatorv1.ConditionTrue {
					Expect(condition.Message).NotTo(ContainSubstring("DRA"), "should not have DRA degraded condition on supported cluster")
				}
			}
		})

		It("verify deviceClassMappings are not rendered and degraded condition is set when DRA APIs are unavailable", func(ctx context.Context) {
			if draSupported {
				Skip("DRA APIs (resource.k8s.io/v1) available on this cluster")
			}
			setKueueConfig(ctx, configuredConfig)
			expectDegradedMissingDependency(ctx, draMissingDependency)

			kueueInstance, err := clients.KueueClient.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred())
			Expect(kueueInstance.Spec.Config.Resources.DeviceClassMappings).To(Equal(configuredConfig.Resources.DeviceClassMappings))

			configMap, err := kubeClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred())
			Expect(configMap.Data["controller_manager_config.yaml"]).NotTo(ContainSubstring("deviceClassMappings"))
		})

	})

	When("enable webhook via opt-in namespaces", func() {
		var (
			testNamespaceWithLabel    = "kueue-managed-test"
			testNamespaceWithoutLabel = "kueue-unmanaged-test"
			labelKey                  = "kueue.openshift.io/managed"
			labelValue                = "true"
			kueueClient               *upstreamkueueclient.Clientset
			testQueue                 = "test-queue"
			builderWithLabel          *testutils.TestResourceBuilder
			builderWithoutLabel       *testutils.TestResourceBuilder
			cleanupClusterQueue       func()
			cleanupLocalQueue         func()
			cleanupResourceFlavor     func()
		)

		JustAfterEach(func(ctx context.Context) {
			testutils.DumpKueueControllerManagerLogs(ctx, kubeClient, 500)
		})

		BeforeAll(func(ctx context.Context) {
			kueueClient = clients.UpstreamKueueClient
			builderWithLabel = testutils.NewTestResourceBuilder(testNamespaceWithLabel, testQueue)
			builderWithoutLabel = testutils.NewTestResourceBuilder(testNamespaceWithoutLabel, testQueue)
			var err error
			// Create namespaces
			_, err = kubeClient.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: testNamespaceWithLabel,
					Labels: map[string]string{
						labelKey: labelValue,
					},
				},
			}, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())

			_, err = kubeClient.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: testNamespaceWithoutLabel,
				},
			}, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())

			cleanupClusterQueue, err = testutils.CreateClusterQueue(ctx, kueueClient)
			Expect(err).NotTo(HaveOccurred())

			// Create LocalQueue in managed namespace
			cleanupLocalQueue, err = testutils.CreateLocalQueue(ctx, kueueClient, testNamespaceWithLabel, testQueue)
			Expect(err).NotTo(HaveOccurred())

			cleanupResourceFlavor, err = testutils.CreateResourceFlavor(ctx, kueueClient)
			Expect(err).NotTo(HaveOccurred())

			nodes, err := kubeClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
			Expect(err).NotTo(HaveOccurred())

			for _, node := range nodes.Items {
				nodeCopy := node.DeepCopy()
				if nodeCopy.Labels == nil {
					nodeCopy.Labels = make(map[string]string)
				}
				nodeCopy.Labels["kueue.x-k8s.io/default-flavor"] = "true"

				patchData := map[string]interface{}{
					"metadata": map[string]interface{}{
						"labels": nodeCopy.Labels,
					},
				}
				patchBytes, _ := json.Marshal(patchData)

				_, err = kubeClient.CoreV1().Nodes().Patch(
					ctx,
					node.Name,
					types.StrategicMergePatchType,
					patchBytes,
					metav1.PatchOptions{},
				)
				Expect(err).NotTo(HaveOccurred(), "failed to label node %s", node.Name)
			}
		})

		AfterAll(func(ctx context.Context) {
			cleanupLocalQueue()
			deleteNamespace(ctx, &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: testNamespaceWithLabel,
				},
			})
			deleteNamespace(ctx, &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: testNamespaceWithoutLabel,
				},
			})

			cleanupClusterQueue()
			cleanupResourceFlavor()
		})

		It("should suspend jobs only in labeled namespaces when labelPolicy=None", func() {
			kueueClientset := clients.KueueClient
			ctx := context.TODO()

			// Verify webhook configuration
			Eventually(func() error {
				validateWebhookConfig(kubeClient, labelKey, labelValue, "job")
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			kueueInstance, err := kueueClientset.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")
			initialKueueInstance := kueueInstance.DeepCopy()
			DeferCleanup(func(cleanupCtx context.Context) {
				applyKueueConfig(cleanupCtx, initialKueueInstance.Spec.Config, kubeClient)
			})
			kueueInstance.Spec.Config.WorkloadManagement.LabelPolicy = ssv1.LabelPolicyNone
			applyKueueConfig(ctx, kueueInstance.Spec.Config, kubeClient)

			// Test labeled namespace
			By("creating job in labeled namespace")
			job := builderWithLabel.NewJob()
			job.Labels = map[string]string{}
			createdJob, err := kubeClient.BatchV1().Jobs(testNamespaceWithLabel).Create(ctx, job, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpJob(ctx, kubeClient, createdJob.Namespace, createdJob.Name)

			fetchWorkload(kueueClient, testNamespaceWithLabel, string(createdJob.UID))

			// Verify job did not start (Kueue interference)
			Eventually(func() *batchv1.JobStatus {
				job, _ := kubeClient.BatchV1().Jobs(testNamespaceWithLabel).Get(ctx, createdJob.Name, metav1.GetOptions{})
				return &job.Status
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(HaveField("Active", BeNumerically("==", 0)), "Job started in labeled namespace")

			By("creating job in unlabeled namespace")
			jobWithoutLabel := builderWithoutLabel.NewJob()
			createdUnlabeledJob, err := kubeClient.BatchV1().Jobs(testNamespaceWithoutLabel).Create(ctx, jobWithoutLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpJob(ctx, kubeClient, createdUnlabeledJob.Namespace, createdUnlabeledJob.Name)

			// Verify job starts normally (no Kueue interference)
			Eventually(func() *batchv1.JobStatus {
				job, _ := kubeClient.BatchV1().Jobs(testNamespaceWithoutLabel).Get(ctx, createdUnlabeledJob.Name, metav1.GetOptions{})
				return &job.Status
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(HaveField("Active", BeNumerically(">=", 1)), "Job not started in unlabeled namespace")

			applyKueueConfig(ctx, initialKueueInstance.Spec.Config, kubeClient)
		})

		It("should manage jobs only in labeled namespaces", func() {
			// Verify webhook configuration
			Eventually(func() error {
				validateWebhookConfig(kubeClient, labelKey, labelValue, "job")
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			ctx := context.TODO()
			// Test labeled namespace
			By("creating job in labeled namespace")
			jobWithLabel := builderWithLabel.NewJob()
			createdJob, err := kubeClient.BatchV1().Jobs(testNamespaceWithLabel).Create(ctx, jobWithLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpJob(ctx, kubeClient, createdJob.Namespace, createdJob.Name)

			verifyWorkloadCreated(kueueClient, testNamespaceWithLabel, string(createdJob.UID))

			By("creating job in labeled namespace not managed by Kueue")
			jobWithoutQueue := builderWithLabel.NewJobWithoutQueue()
			createdUnmanagedJob, err := kubeClient.BatchV1().Jobs(testNamespaceWithLabel).Create(ctx, jobWithoutQueue, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpJob(ctx, kubeClient, createdUnmanagedJob.Namespace, createdUnmanagedJob.Name)

			Eventually(func() *batchv1.JobStatus {
				job, _ := kubeClient.BatchV1().Jobs(testNamespaceWithLabel).Get(ctx, createdUnmanagedJob.Name, metav1.GetOptions{})
				return &job.Status
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(HaveField("Active", BeNumerically(">=", 1)), "Job not managed by Kueue in labeled namespace")

			By("creating job in unlabeled namespace")
			jobWithoutLabel := builderWithoutLabel.NewJob()
			createdUnlabeledJob, err := kubeClient.BatchV1().Jobs(testNamespaceWithoutLabel).Create(ctx, jobWithoutLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpJob(ctx, kubeClient, createdUnlabeledJob.Namespace, createdUnlabeledJob.Name)
			// Verify job starts normally (no Kueue interference)
			Eventually(func() *batchv1.JobStatus {
				job, _ := kubeClient.BatchV1().Jobs(testNamespaceWithoutLabel).Get(ctx, createdUnlabeledJob.Name, metav1.GetOptions{})
				return &job.Status
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(HaveField("Active", BeNumerically(">=", 1)), "Job not started in unlabeled namespace")
		})

		It("should manage pods only in labeled namespaces", func() {
			// Verify webhook configuration
			Eventually(func() error {
				validateWebhookConfig(kubeClient, labelKey, labelValue, "pod")
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			// Test labeled namespace
			By("creating pod in labeled namespace")
			podWithLabel := builderWithLabel.NewPod()
			ctx := context.TODO()
			createdPod, err := kubeClient.CoreV1().Pods(testNamespaceWithLabel).Create(ctx, podWithLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdPod)

			verifyWorkloadCreated(kueueClient, testNamespaceWithLabel, string(createdPod.UID))

			By("creating pod in labeled namespace not managed by Kueue")
			podWithoutQueue := builderWithLabel.NewPodWithoutQueue()
			createdUnmanagedPod, err := kubeClient.CoreV1().Pods(testNamespaceWithLabel).Create(ctx, podWithoutQueue, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdUnmanagedPod)

			Eventually(func() corev1.PodPhase {
				pod, _ := kubeClient.CoreV1().Pods(testNamespaceWithLabel).Get(ctx, createdUnmanagedPod.Name, metav1.GetOptions{})
				return pod.Status.Phase
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(corev1.PodRunning), "Pod not managed by Kueue in labeled namespace")

			By("creating pod in unlabeled namespace")
			podWithoutLabel := builderWithoutLabel.NewPod()
			createdUnlabeledPod, err := kubeClient.CoreV1().Pods(testNamespaceWithoutLabel).Create(ctx, podWithoutLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdUnlabeledPod)

			// Verify pod starts normally (no Kueue interference)
			Eventually(func() corev1.PodPhase {
				pod, _ := kubeClient.CoreV1().Pods(testNamespaceWithoutLabel).Get(ctx, createdUnlabeledPod.Name, metav1.GetOptions{})
				return pod.Status.Phase
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(corev1.PodRunning), "Pod not running in unlabeled namespace")
		})
		It("should manage deployments only in labeled namespaces", func() {
			// Verify webhook configuration
			Eventually(func() error {
				validateWebhookConfig(kubeClient, labelKey, labelValue, "deployment")
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())
			ctx := context.TODO()
			By("creating deployment in labeled namespace")
			deployWithLabel := builderWithLabel.NewDeployment()
			createdDeploy, err := kubeClient.AppsV1().Deployments(testNamespaceWithLabel).Create(ctx, deployWithLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdDeploy)

			// Get the deployment's pod
			var deploymentPod *corev1.Pod
			Eventually(func() error {
				pods, err := kubeClient.CoreV1().Pods(testNamespaceWithLabel).List(ctx, metav1.ListOptions{
					LabelSelector: "app=test-deployment",
				})
				if err != nil || len(pods.Items) == 0 {
					return fmt.Errorf("no pods found for deployment")
				}
				deploymentPod = &pods.Items[0]
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			verifyWorkloadCreated(kueueClient, testNamespaceWithLabel, string(deploymentPod.UID))

			By("verifying deployment pods are available")
			Eventually(func() int32 {
				deploy, _ := kubeClient.AppsV1().Deployments(testNamespaceWithLabel).Get(ctx, createdDeploy.Name, metav1.GetOptions{})
				return deploy.Status.AvailableReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "Deployment not available")

			By("creating deployment in labeled namespace not managed by Kueue")
			deployWithoutQueue := builderWithLabel.NewDeploymentWithoutQueue()
			createdUnmanagedDeploy, err := kubeClient.AppsV1().Deployments(testNamespaceWithLabel).Create(ctx, deployWithoutQueue, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdUnmanagedDeploy)

			Eventually(func() int32 {
				deploy, _ := kubeClient.AppsV1().Deployments(testNamespaceWithLabel).Get(ctx, createdUnmanagedDeploy.Name, metav1.GetOptions{})
				return deploy.Status.AvailableReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "Deployment not managed by Kueue in labeled namespace")

			By("creating deployment in unlabeled namespace")
			deployWithoutLabel := builderWithoutLabel.NewDeployment()
			createdUnlabeledDeploy, err := kubeClient.AppsV1().Deployments(testNamespaceWithoutLabel).Create(ctx, deployWithoutLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdUnlabeledDeploy)

			Eventually(func() int32 {
				deploy, _ := kubeClient.AppsV1().Deployments(testNamespaceWithoutLabel).Get(ctx, createdUnlabeledDeploy.Name, metav1.GetOptions{})
				return deploy.Status.AvailableReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "Deployment in unlabeled namespace not available")
		})
		It("should manage statefulsets only in labeled namespaces", func() {
			// Verify webhook configuration
			Eventually(func() error {
				validateWebhookConfig(kubeClient, labelKey, labelValue, "statefulset")
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			By("creating statefulset in labeled namespace")
			ctx := context.TODO()
			ssWithLabel := builderWithLabel.NewStatefulSet()
			createdSS, err := kubeClient.AppsV1().StatefulSets(testNamespaceWithLabel).Create(ctx, ssWithLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdSS)

			// Wait for StatefulSet to create pod
			var ssPod *corev1.Pod
			Eventually(func() error {
				pods, err := kubeClient.CoreV1().Pods(testNamespaceWithLabel).List(ctx, metav1.ListOptions{
					LabelSelector: "app=test-statefulset",
				})
				if err != nil || len(pods.Items) == 0 {
					return fmt.Errorf("no pods found for statefulset")
				}
				ssPod = &pods.Items[0]
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			workload := verifyWorkloadCreated(kueueClient, testNamespaceWithLabel, string(ssPod.UID))
			defer testutils.CleanUpWorkload(ctx, kueueClient, testNamespaceWithLabel, workload)

			By("verifying statefulset pods are running")
			Eventually(func() int32 {
				ss, _ := kubeClient.AppsV1().StatefulSets(testNamespaceWithLabel).Get(ctx, createdSS.Name, metav1.GetOptions{})
				return ss.Status.ReadyReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "StatefulSet not ready")

			By("creating statefulset in labeled namespace not managed by Kueue")
			ssWithoutQueue := builderWithLabel.NewStatefulSetWithoutQueue()
			createdUnmanagedSS, err := kubeClient.AppsV1().StatefulSets(testNamespaceWithLabel).Create(ctx, ssWithoutQueue, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdUnmanagedSS)

			Eventually(func() int32 {
				ss, _ := kubeClient.AppsV1().StatefulSets(testNamespaceWithLabel).Get(ctx, createdUnmanagedSS.Name, metav1.GetOptions{})
				return ss.Status.ReadyReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "StatefulSet not managed by Kueue in labeled namespace")

			By("creating statefulset in unlabeled namespace")
			ssWithoutLabel := builderWithoutLabel.NewStatefulSet()
			createdUnlabeledSS, err := kubeClient.AppsV1().StatefulSets(testNamespaceWithoutLabel).Create(ctx, ssWithoutLabel, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, createdUnlabeledSS)

			Eventually(func() int32 {
				ss, _ := kubeClient.AppsV1().StatefulSets(testNamespaceWithoutLabel).Get(ctx, createdUnlabeledSS.Name, metav1.GetOptions{})
				return ss.Status.ReadyReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "StatefulSet in unlabeled namespace not ready")
		})

		It("should suspend jobsets only in labeled namespaces when labelPolicy=None", func(ctx context.Context) {
			kueueClientset := clients.KueueClient

			By("Updating Kueue configuration with labelPolicy=None")
			kueueInstance, err := kueueClientset.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")
			initialKueueInstance := kueueInstance.DeepCopy()
			DeferCleanup(func(cleanupCtx context.Context) {
				applyKueueConfig(cleanupCtx, initialKueueInstance.Spec.Config, kubeClient)
			})
			kueueInstance.Spec.Config.WorkloadManagement.LabelPolicy = "None"
			applyKueueConfig(ctx, kueueInstance.Spec.Config, kubeClient)

			jobsetInUnlabeledNamespace := builderWithoutLabel.NewJobSetWithoutQueue()
			jobsetInLabeledNamespace := builderWithLabel.NewJobSetWithoutQueue()

			By("creating jobset in unlabeled namespace")
			Expect(genericClient.Create(ctx, jobsetInUnlabeledNamespace)).Should(Succeed())
			defer testutils.CleanUpObject(ctx, genericClient, jobsetInUnlabeledNamespace)

			By("verifying jobset did start in unlabeled namespace")
			Eventually(func() error {
				isJobSetRunning, err := testutils.IsJobSetRunning(ctx, genericClient, jobsetInUnlabeledNamespace)
				if err != nil {
					return err
				}
				if !isJobSetRunning {
					return fmt.Errorf("jobset is not running")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Incorrect jobset status in unlabeled namespace")

			By("creating jobset in labeled namespace")
			err = genericClient.Create(ctx, jobsetInLabeledNamespace)
			Expect(err).NotTo(HaveOccurred())
			defer testutils.CleanUpObject(ctx, genericClient, jobsetInLabeledNamespace)

			By("verifying workload is created")
			fetchWorkload(kueueClient, testNamespaceWithLabel, string(jobsetInLabeledNamespace.UID))

			By("verifying jobset did not start in labeled namespace")
			Eventually(func() error {
				jobset := &jobsetapi.JobSet{}
				err := genericClient.Get(ctx, client.ObjectKeyFromObject(jobsetInLabeledNamespace), jobset)
				if err != nil {
					return err
				}
				if len(jobset.Status.ReplicatedJobsStatus) == 0 {
					return fmt.Errorf("no replicated jobs status found")
				}
				if jobset.Status.ReplicatedJobsStatus[0].Suspended == 0 {
					return fmt.Errorf("jobset is not suspended")
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Incorrect jobset status in labeled namespace")

			applyKueueConfig(ctx, initialKueueInstance.Spec.Config, kubeClient)
		})

		It("should manage LeaderWorkerSet without queue name in labeled namespace when labelPolicy=None", func() {
			kueueClientset := clients.KueueClient
			ctx := context.TODO()

			kueueInstance, err := kueueClientset.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")
			initialKueueInstance := kueueInstance.DeepCopy()
			DeferCleanup(func(cleanupCtx context.Context) {
				applyKueueConfig(cleanupCtx, initialKueueInstance.Spec.Config, kubeClient)
			})
			kueueInstance.Spec.Config.WorkloadManagement.LabelPolicy = ssv1.LabelPolicyNone
			applyKueueConfig(ctx, kueueInstance.Spec.Config, kubeClient)

			By("creating LeaderWorkerSet without queue name in labeled namespace")
			lwsWithoutQueue := builderWithLabel.NewLeaderWorkerSet(testutils.LeaderWorkerSetOptions{
				QueueName:         "",
				PriorityClassName: "",
				Size:              0,
			})
			Expect(genericClient.Create(ctx, lwsWithoutQueue)).To(Succeed(), "Failed to create LeaderWorkerSet")
			defer testutils.CleanUpObject(ctx, genericClient, lwsWithoutQueue)

			By("verifying workload is created for LeaderWorkerSet without queue name")
			Eventually(func() error {
				workloads, err := kueueClient.KueueV1beta2().Workloads(testNamespaceWithLabel).List(ctx, metav1.ListOptions{})
				if err != nil {
					return err
				}

				for _, wl := range workloads.Items {
					for _, ownerRef := range wl.OwnerReferences {
						if ownerRef.UID == lwsWithoutQueue.GetUID() {
							return nil
						}
					}
				}
				return fmt.Errorf("no workload found for LeaderWorkerSet")
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())

			By("verifying LeaderWorkerSet pods are created in managed namespace")
			var lwsPods []corev1.Pod
			Eventually(func() error {
				pods, err := kubeClient.CoreV1().Pods(testNamespaceWithLabel).List(ctx, metav1.ListOptions{
					LabelSelector: fmt.Sprintf("leaderworkerset.sigs.k8s.io/name=%s", lwsWithoutQueue.Name),
				})
				if err != nil {
					return err
				}
				if len(pods.Items) == 0 {
					return fmt.Errorf("no pods found for LeaderWorkerSet")
				}
				lwsPods = pods.Items
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "LeaderWorkerSet pods should be created in managed namespace")

			By("verifying LeaderWorkerSet pods are in SchedulingGated state")
			for _, pod := range lwsPods {
				Eventually(func() error {
					currentPod, err := kubeClient.CoreV1().Pods(testNamespaceWithLabel).Get(ctx, pod.Name, metav1.GetOptions{})
					if err != nil {
						return err
					}

					// If schedulingGates is not empty, the pod is in SchedulingGated state
					if len(currentPod.Spec.SchedulingGates) == 0 {
						return fmt.Errorf("pod %s does not have scheduling gates", pod.Name)
					}

					return nil
				}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Pod %s should be in SchedulingGated state", pod.Name)
			}

			applyKueueConfig(ctx, initialKueueInstance.Spec.Config, kubeClient)
		})

		It("should not manage LeaderWorkerSet without queue name in unlabeled namespace when labelPolicy=None", func() {
			kueueClientset := clients.KueueClient
			ctx := context.TODO()

			kueueInstance, err := kueueClientset.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")
			initialKueueInstance := kueueInstance.DeepCopy()
			DeferCleanup(func(cleanupCtx context.Context) {
				applyKueueConfig(cleanupCtx, initialKueueInstance.Spec.Config, kubeClient)
			})
			kueueInstance.Spec.Config.WorkloadManagement.LabelPolicy = ssv1.LabelPolicyNone
			applyKueueConfig(ctx, kueueInstance.Spec.Config, kubeClient)

			By("creating LeaderWorkerSet without queue name in unlabeled namespace")
			lwsWithoutQueue := builderWithoutLabel.NewLeaderWorkerSet(testutils.LeaderWorkerSetOptions{
				QueueName:         "",
				PriorityClassName: "",
				Size:              0,
			})
			Expect(genericClient.Create(ctx, lwsWithoutQueue)).To(Succeed(), "Failed to create LeaderWorkerSet")
			defer testutils.CleanUpObject(ctx, genericClient, lwsWithoutQueue)

			By("verifying no workload is created for LeaderWorkerSet in unlabeled namespace")
			expectNoWorkloadForJob(ctx, kueueClient, testNamespaceWithoutLabel, lwsWithoutQueue.GetUID(),
				"No workload should be created for a LeaderWorkerSet in an unlabeled namespace",
				testutils.ConsistentlyLongTimeout, testutils.ConsistentlyLongPoll)

			By("verifying LeaderWorkerSet pods are running in unlabeled namespace")
			Eventually(func() error {
				pods, err := kubeClient.CoreV1().Pods(testNamespaceWithoutLabel).List(ctx, metav1.ListOptions{
					LabelSelector: fmt.Sprintf("leaderworkerset.sigs.k8s.io/name=%s", lwsWithoutQueue.Name),
				})
				if err != nil {
					return err
				}
				if len(pods.Items) == 0 {
					return fmt.Errorf("no pods found for LeaderWorkerSet")
				}
				for _, pod := range pods.Items {
					if pod.Status.Phase != corev1.PodRunning {
						return fmt.Errorf("pod %s is not running, phase: %s", pod.Name, pod.Status.Phase)
					}
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "LeaderWorkerSet pods should be running in unlabeled namespace")

			applyKueueConfig(ctx, initialKueueInstance.Spec.Config, kubeClient)
		})

		It("should not manage a LeaderWorkerSet in a namespace that is not managed", func(ctx context.Context) {
			ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "lws-e2e-unmanaged-"}}
			cleanupNs, err := testutils.CreateNamespace(kubeClient, ns)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(cleanupNs)

			lws := testutils.NewTestResourceBuilder(ns.Name, "test-lq").NewLeaderWorkerSet(testutils.LeaderWorkerSetOptions{
				QueueName: "test-lq",
			})
			Expect(genericClient.Create(ctx, lws)).To(Succeed())
			DeferCleanup(testutils.CleanUpObject, ctx, genericClient, lws)

			By("verifying no workload is created for LeaderWorkerSet in unmanaged namespace")
			expectNoWorkloadForJob(ctx, kueueClient, ns.Name, lws.GetUID(),
				"No workload should be created for a LeaderWorkerSet in an unmanaged namespace",
				testutils.ConsistentlyLongTimeout, testutils.ConsistentlyLongPoll)

			By("verifying LeaderWorkerSet pods are running in unmanaged namespace")
			Eventually(func() error {
				pods, err := kubeClient.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{
					LabelSelector: fmt.Sprintf("leaderworkerset.sigs.k8s.io/name=%s", lws.Name),
				})
				if err != nil {
					return err
				}
				if len(pods.Items) == 0 {
					return fmt.Errorf("no pods found for LeaderWorkerSet")
				}
				for _, pod := range pods.Items {
					if pod.Status.Phase != corev1.PodRunning {
						return fmt.Errorf("pod %s is not running, phase: %s", pod.Name, pod.Status.Phase)
					}
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "LeaderWorkerSet pods should be running in unmanaged namespace")
		})

		It("should not manage a Deployment in a namespace that is not managed", func(ctx context.Context) {
			ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "deploy-e2e-unmanaged-"}}
			cleanupNs, err := testutils.CreateNamespace(kubeClient, ns)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(cleanupNs)

			deploy := testutils.NewTestResourceBuilder(ns.Name, "test-lq").NewDeployment()
			createdDeploy, err := kubeClient.AppsV1().Deployments(ns.Name).Create(ctx, deploy, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(testutils.CleanUpObject, ctx, genericClient, createdDeploy)

			By("verifying Deployment becomes available in unmanaged namespace")
			Eventually(func() int32 {
				d, _ := kubeClient.AppsV1().Deployments(ns.Name).Get(ctx, createdDeploy.Name, metav1.GetOptions{})
				return d.Status.AvailableReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "Deployment should be available in unmanaged namespace")

			By("verifying no workload is created for Deployment pods in unmanaged namespace")
			pods, err := kubeClient.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{
				LabelSelector: "app=test-deployment",
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(pods.Items).NotTo(BeEmpty())
			for _, pod := range pods.Items {
				expectNoWorkloadForJob(ctx, kueueClient, ns.Name, pod.UID,
					"No workload should be created for a Deployment pod in an unmanaged namespace",
					testutils.ConsistentlyTimeout, testutils.ConsistentlyPoll)
			}
		})

		It("should not manage a StatefulSet in a namespace that is not managed", func(ctx context.Context) {
			ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "ss-e2e-unmanaged-"}}
			cleanupNs, err := testutils.CreateNamespace(kubeClient, ns)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(cleanupNs)

			ss := testutils.NewTestResourceBuilder(ns.Name, "test-lq").NewStatefulSet()
			createdSS, err := kubeClient.AppsV1().StatefulSets(ns.Name).Create(ctx, ss, metav1.CreateOptions{})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(testutils.CleanUpObject, ctx, genericClient, createdSS)

			By("verifying StatefulSet becomes ready in unmanaged namespace")
			Eventually(func() int32 {
				s, _ := kubeClient.AppsV1().StatefulSets(ns.Name).Get(ctx, createdSS.Name, metav1.GetOptions{})
				return s.Status.ReadyReplicas
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Equal(int32(1)), "StatefulSet should be ready in unmanaged namespace")

			By("verifying no workload is created for StatefulSet pods in unmanaged namespace")
			pods, err := kubeClient.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{
				LabelSelector: "app=test-statefulset",
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(pods.Items).NotTo(BeEmpty())
			for _, pod := range pods.Items {
				expectNoWorkloadForJob(ctx, kueueClient, ns.Name, pod.UID,
					"No workload should be created for a StatefulSet pod in an unmanaged namespace",
					testutils.ConsistentlyTimeout, testutils.ConsistentlyPoll)
			}
		})

		It("should expose metrics endpoint with TLS", func() {
			ctx := context.TODO()
			var (
				err                error
				podName            = "curl-metrics-test"
				containerName      = "curl-metrics"
				certMountPath      = "/etc/kueue/metrics/certs"
				metricsServiceName = "kueue-controller-manager-metrics-service"
				kueueClient        = clients.UpstreamKueueClient
			)

			By("creating workloads")
			_, err = testutils.CreateWorkload(kueueClient, testNamespaceWithLabel, testQueue, "test-workload")
			Expect(err).NotTo(HaveOccurred())

			_, err = testutils.CreateWorkload(kueueClient, testNamespaceWithLabel, testQueue, "test-workload-2")
			Expect(err).NotTo(HaveOccurred())

			By("Creating curl test pod")
			curlPod := testutils.MakeCurlMetricsPod(testutils.OperatorNamespace)
			podCleanupFn, err := testutils.CreatePod(kubeClient, curlPod.Obj())
			Expect(err).NotTo(HaveOccurred(), "failed to create curl metrics test pod")
			defer podCleanupFn()

			Eventually(func() error {
				pod, err := kubeClient.CoreV1().Pods(testutils.OperatorNamespace).Get(ctx, podName, metav1.GetOptions{})
				if err != nil {
					return fmt.Errorf("failed to get pod: %w", err)
				}
				if pod.Status.Phase != corev1.PodRunning {
					return fmt.Errorf("pod %q not ready, phase: %s", podName, pod.Status.Phase)
				}
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "curl-metrics-test pod did not become ready")

			Eventually(func() error {
				metricsOutput, _, err := Kexecute(ctx, clients.RestConfig, kubeClient, testutils.OperatorNamespace, podName, containerName,
					[]string{
						"/bin/sh", "-c",
						fmt.Sprintf(
							"curl -s --cacert %s/ca.crt -H \"Authorization: Bearer $(cat /var/run/secrets/kubernetes.io/serviceaccount/token)\" https://%s.%s.svc.cluster.local:8443/metrics",
							certMountPath,
							metricsServiceName,
							testutils.OperatorNamespace,
						),
					})
				if err != nil {
					return fmt.Errorf("exec into pod failed: %w", err)
				}

				if !strings.Contains(string(metricsOutput), "kueue_quota_reserved_workloads_total") {
					return fmt.Errorf("expected metric not found in output")
				}

				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "expected HTTP 200 OK from metrics endpoint")
		})
	})
	When("cleaning up Kueue resources", Label("disruptive"), func() {
		var (
			kueueName       = "cluster"
			kueueClientset  *kueueclient.Clientset
			dynamicClient   dynamic.Interface
			labelKey        = "kueue.openshift.io/managed"
			labelValue      = "true"
			labelLocalQueue = "kueue.x-k8s.io/queue-name"
			localQueueName  = "test-localqueue"
		)

		JustAfterEach(func(ctx context.Context) {
			testutils.DumpKueueControllerManagerLogs(ctx, kubeClient, 500)
		})

		BeforeEach(func() {
			kueueClientset = clients.KueueClient
			dynamicClient = clients.DynamicClient
		})

		It("should delete Kueue instance and verify cleanup", func() {
			ctx := context.TODO()

			// First, create some Kueue Custom Resources to test that they are NOT deleted
			// This addresses OCPBUGS-62254: Kueue uninstall does not delete all Kueue CRs
			klog.Infof("Creating Kueue Custom Resources to test they are NOT deleted when Kueue CR is deleted")

			By("create a resourceFlavor")
			cleanupResourceFlavorFn, err := testutils.CreateResourceFlavor(ctx, clients.UpstreamKueueClient)
			Expect(err).ToNot(HaveOccurred(), "Failed to create ResourceFlavor")
			defer cleanupResourceFlavorFn()

			By("create clusterQueue")
			cleanupClusterQueueFn, err := testutils.CreateClusterQueue(ctx, clients.UpstreamKueueClient)
			Expect(err).ToNot(HaveOccurred(), "Failed to create ClusterQueue")
			defer cleanupClusterQueueFn()

			// Create a test namespace for LocalQueue
			testNamespace := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					GenerateName: "kueue-namespace-",
					Labels: map[string]string{
						labelKey: labelValue,
					},
				},
			}
			_, err = testutils.CreateNamespace(kubeClient, testNamespace)
			Expect(err).ToNot(HaveOccurred(), "Failed to create test namespace")

			By("create a LocalQueue in the test namespace")
			var cleanupLocalQueueFn func()
			Eventually(func() error {
				var createErr error
				cleanupLocalQueueFn, createErr = testutils.CreateLocalQueue(ctx, clients.UpstreamKueueClient, testNamespace.Name, localQueueName)
				return createErr
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Failed to create LocalQueue")
			defer cleanupLocalQueueFn()

			job := &batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-job",
					Namespace: testNamespace.Name,
					Labels: map[string]string{
						labelLocalQueue: localQueueName,
					},
				},
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							RestartPolicy: corev1.RestartPolicyNever,
							Containers: []corev1.Container{
								{
									Name:    "test-container",
									Image:   "busybox",
									Command: []string{"sh", "-c", "echo 'Hello World'"},
								},
							},
						},
					},
				},
			}
			jobCleanupFn, err := testutils.CreateJob(kubeClient, job)
			Expect(err).ToNot(HaveOccurred(), "Failed to create test job")
			defer jobCleanupFn()

			var jobWorkloadName string
			By("wait for workload to be created for job")
			Eventually(func() error {
				workloads, err := clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list workloads: %v", err)
				}
				if len(workloads.Items) == 0 {
					return fmt.Errorf("No workloads found for job")
				}
				jobWorkloadName = workloads.Items[0].Name
				klog.Infof("Found workload %s for job %s", jobWorkloadName, job.Name)
				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Workload was not created for job")

			By("create a LeaderWorkerSet in the test namespace")
			builder := testutils.NewTestResourceBuilder(testNamespace.Name, localQueueName)
			lws := builder.NewLeaderWorkerSet(testutils.LeaderWorkerSetOptions{
				QueueName:         localQueueName,
				PriorityClassName: "",
				Size:              1,
			})
			Expect(genericClient.Create(ctx, lws)).To(Succeed(), "Failed to create LeaderWorkerSet")
			defer testutils.CleanUpObject(ctx, genericClient, lws)

			var lwsWorkloadName string
			By("wait for workload to be created for LeaderWorkerSet")
			Eventually(func() error {
				workloads, err := clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list workloads: %v", err)
				}
				for _, wl := range workloads.Items {
					for _, ownerRef := range wl.OwnerReferences {
						if ownerRef.UID == lws.GetUID() {
							lwsWorkloadName = wl.Name
							return nil
						}
					}
				}
				return fmt.Errorf("No workload found for LeaderWorkerSet")
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Workload was not created for LeaderWorkerSet")

			By("create a JobSet in the test namespace")
			jobset := builder.NewJobSet()
			Expect(genericClient.Create(ctx, jobset)).To(Succeed(), "Failed to create JobSet")
			defer testutils.CleanUpObject(ctx, genericClient, jobset)

			var jobsetWorkloadName string
			By("wait for workload to be created for JobSet")
			Eventually(func() error {
				workloads, err := clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list workloads: %v", err)
				}
				for _, wl := range workloads.Items {
					for _, ownerRef := range wl.OwnerReferences {
						if ownerRef.UID == jobset.GetUID() {
							jobsetWorkloadName = wl.Name
							return nil
						}
					}
				}
				return fmt.Errorf("No workload found for JobSet")
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Workload was not created for JobSet")

			By("verify the Kueue instance exists and delete it")
			_, err = kueueClientset.KueueV1().Kueues().Get(ctx, kueueName, metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")

			err = kueueClientset.KueueV1().Kueues().Delete(ctx, kueueName, metav1.DeleteOptions{})
			Expect(err).ToNot(HaveOccurred(), "Failed to delete Kueue instance")

			Eventually(func() error {
				_, err := kueueClientset.KueueV1().Kueues().Get(ctx, kueueName, metav1.GetOptions{})
				if err == nil {
					return fmt.Errorf("Kueue instance %s still exists", kueueName)
				}

				By("verify that Kueue Custom Resources are NOT deleted when Kueue CR is deleted")

				clusterQueues, err := clients.UpstreamKueueClient.KueueV1beta2().ClusterQueues().List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list ClusterQueues: %v", err)
				}
				if len(clusterQueues.Items) == 0 {
					return fmt.Errorf("Expected ClusterQueues to still exist after Kueue CR deletion, but none found")
				}
				klog.Infof("Found %d ClusterQueues still existing after Kueue CR deletion", len(clusterQueues.Items))

				resourceFlavors, err := clients.UpstreamKueueClient.KueueV1beta2().ResourceFlavors().List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list ResourceFlavors: %v", err)
				}
				if len(resourceFlavors.Items) == 0 {
					return fmt.Errorf("Expected ResourceFlavors to still exist after Kueue CR deletion, but none found")
				}
				klog.Infof("Found %d ResourceFlavors still existing after Kueue CR deletion", len(resourceFlavors.Items))

				localQueues, err := clients.UpstreamKueueClient.KueueV1beta2().LocalQueues(testNamespace.Name).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list LocalQueues: %v", err)
				}
				if len(localQueues.Items) == 0 {
					return fmt.Errorf("Expected LocalQueues to still exist after Kueue CR deletion, but none found")
				}
				klog.Infof("Found %d LocalQueues still existing after Kueue CR deletion", len(localQueues.Items))

				workloads, err := clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list Workloads: %v", err)
				}
				if len(workloads.Items) == 0 {
					return fmt.Errorf("Expected Workloads to still exist after Kueue CR deletion, but none found")
				}
				klog.Infof("Found %d Workloads still existing after Kueue CR deletion", len(workloads.Items))

				_, err = clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).Get(ctx, jobWorkloadName, metav1.GetOptions{})
				if err != nil {
					return fmt.Errorf("Expected Workload %s to still exist after Kueue CR deletion: %v", jobWorkloadName, err)
				}
				klog.Infof("Workload %s for job still exists after Kueue CR deletion", jobWorkloadName)

				_, err = clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).Get(ctx, lwsWorkloadName, metav1.GetOptions{})
				if err != nil {
					return fmt.Errorf("Expected Workload %s to still exist after Kueue CR deletion: %v", lwsWorkloadName, err)
				}
				klog.Infof("Workload %s for LeaderWorkerSet still exists after Kueue CR deletion", lwsWorkloadName)

				_, err = clients.UpstreamKueueClient.KueueV1beta2().Workloads(testNamespace.Name).Get(ctx, jobsetWorkloadName, metav1.GetOptions{})
				if err != nil {
					return fmt.Errorf("Expected Workload %s to still exist after Kueue CR deletion: %v", jobsetWorkloadName, err)
				}
				klog.Infof("Workload %s for JobSet still exists after Kueue CR deletion", jobsetWorkloadName)

				clusterRoles, err := kubeClient.RbacV1().ClusterRoles().List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failure on fetching cluster roles: %v", err)
				}
				klog.Infof("Verifying removal of Cluster Roles")
				bundleClusterRoleNames := []string{
					"kueue-batch-user-role",
					"kueue-batch-admin-role",
				}
				for _, role := range clusterRoles.Items {
					if strings.Contains(role.Name, "kueue") && !strings.Contains(role.Name, "kueue-operator") && !strings.Contains(role.Name, "openshift.io") && !slices.Contains(bundleClusterRoleNames, role.Name) {
						return fmt.Errorf("ClusterRole %s still exists", role.Name)
					}
				}

				clusterRoleBindings, err := kubeClient.RbacV1().ClusterRoleBindings().List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failure on fetching cluster role bindings: %v", err)
				}
				klog.Infof("Verifying removal of Cluster Role Bindings")
				for _, binding := range clusterRoleBindings.Items {
					if strings.Contains(binding.Name, "kueue") && !strings.Contains(binding.Name, "kueue-operator") {
						return fmt.Errorf("ClusterRoleBinding %s still exists", binding.Name)
					}
				}

				mutatingwebhooks, _ := kubeClient.AdmissionregistrationV1().MutatingWebhookConfigurations().List(ctx, metav1.ListOptions{})
				klog.Infof("Verifying removal of Mutating Webhooks")
				for _, wh := range mutatingwebhooks.Items {
					if strings.Contains(wh.Name, "kueue") {
						return fmt.Errorf("MutatingWebhookConfiguration %s still exists", wh.Name)
					}
				}

				validatingwebhooks, _ := kubeClient.AdmissionregistrationV1().ValidatingWebhookConfigurations().List(ctx, metav1.ListOptions{})
				klog.Infof("Verifying removal of Validating Webhooks")
				for _, wh := range validatingwebhooks.Items {
					if strings.Contains(wh.Name, "kueue") {
						return fmt.Errorf("ValidatingWebhookConfiguration %s still exists", wh.Name)
					}
				}

				certManagerResources := []string{"certificates", "issuers"}
				for _, resource := range certManagerResources {
					gvr := schema.GroupVersionResource{
						Group:    "cert-manager.io",
						Version:  "v1",
						Resource: resource,
					}

					klog.Infof("Verifying removal of %s instances in namespace %s", resource, testutils.OperatorNamespace)

					crList, err := dynamicClient.Resource(gvr).Namespace(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						return fmt.Errorf("Failed to list instances of %s: %v", resource, err)
					}

					if len(crList.Items) > 0 {
						return fmt.Errorf("%s instances still exist in namespace %s", resource, testutils.OperatorNamespace)
					}
				}

				klog.Infof("Verifying removal of ConfigMap: kueue-manager-config")
				_, err = kubeClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
				if err == nil {
					return fmt.Errorf("ConfigMap kueue-manager-config still exists")
				}

				secretNames := []string{"kueue-webhook-server-cert", "metrics-server-cert"}
				for _, secretName := range secretNames {
					klog.Infof("Verifying removal of Secret: %s", secretName)
					_, err := kubeClient.CoreV1().Secrets(testutils.OperatorNamespace).Get(ctx, secretName, metav1.GetOptions{})
					if err == nil {
						return fmt.Errorf("Secret %s still exists", secretName)
					}
				}

				klog.Infof("Verifying removal of ServiceAccount: kueue-controller-manager")
				_, err = kubeClient.CoreV1().ServiceAccounts(testutils.OperatorNamespace).Get(ctx, "kueue-controller-manager", metav1.GetOptions{})
				if err == nil {
					return fmt.Errorf("ServiceAccount kueue-controller-manager still exists")
				}

				klog.Infof("Verifying removal of all NetworkPolicies in namespace: %s", testutils.OperatorNamespace)
				networkPolicyList, err := kubeClient.NetworkingV1().NetworkPolicies(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list NetworkPolicies: %v", err)
				}
				if len(networkPolicyList.Items) > 0 {
					var networkPolicyNames []string
					for _, netpl := range networkPolicyList.Items {
						networkPolicyNames = append(networkPolicyNames, netpl.Name)
					}
					return fmt.Errorf("NetworkPolicies still exist in namespace %s: %v", testutils.OperatorNamespace, networkPolicyNames)
				}

				klog.Infof("Verifying removal of all Services in namespace: %s", testutils.OperatorNamespace)
				serviceList, err := kubeClient.CoreV1().Services(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
				if err != nil {
					return fmt.Errorf("Failed to list Services: %v", err)
				}
				if len(serviceList.Items) > 0 {
					var serviceNames []string
					for _, svc := range serviceList.Items {
						serviceNames = append(serviceNames, svc.Name)
					}
					return fmt.Errorf("Services still exist in namespace %s: %v", testutils.OperatorNamespace, serviceNames)
				}

				_, err = kubeClient.FlowcontrolV1().PriorityLevelConfigurations().Get(ctx, "kueue-visibility", metav1.GetOptions{})
				if err == nil || (err != nil && !apierrors.IsNotFound(err)) {
					return fmt.Errorf("PriorityLevelConfiguration still exists: %v", err)
				}

				_, err = kubeClient.FlowcontrolV1().FlowSchemas().Get(ctx, "visibility", metav1.GetOptions{})
				if err == nil || (err != nil && !apierrors.IsNotFound(err)) {
					return fmt.Errorf("FlowSchema still exists: %v", err)
				}

				_, err = clients.ApiregistrationClient.APIServices().Get(ctx, "visibility.kueue.x-k8s.io", metav1.GetOptions{})
				if err == nil || (err != nil && !apierrors.IsNotFound(err)) {
					return fmt.Errorf("APIService still exists: %v", err)
				}

				return nil
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Resources were not cleaned up properly")
		})

		It("should redeploy Kueue instance and verify pod is ready", func() {
			ctx := context.TODO()

			klog.Infof("Redeploying Kueue instance")

			// Check if the instance already exists (e.g. if the deletion spec failed)
			needsCreate := true
			existing, err := kueueClientset.KueueV1().Kueues().Get(ctx, kueueName, metav1.GetOptions{})
			if err == nil {
				if existing.DeletionTimestamp != nil {
					// Instance is terminating; wait for it to be fully deleted before recreating
					klog.Infof("Kueue instance %s is terminating, waiting for deletion to complete", kueueName)
					Eventually(func() bool {
						_, getErr := kueueClientset.KueueV1().Kueues().Get(ctx, kueueName, metav1.GetOptions{})
						return apierrors.IsNotFound(getErr)
					}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(BeTrue(), "Kueue instance did not finish deleting")
				} else {
					klog.Infof("Kueue instance %s already exists, skipping creation", kueueName)
					needsCreate = false
				}
			}

			if needsCreate {
				requiredSS := testutils.NewKueueDefault()
				_, err = kueueClientset.KueueV1().Kueues().Create(ctx, requiredSS.GetKueue(), metav1.CreateOptions{})
				Expect(err).ToNot(HaveOccurred(), "Failed to create Kueue instance")

				Eventually(func() error {
					_, err := kueueClientset.KueueV1().Kueues().Get(ctx, kueueName, metav1.GetOptions{})
					return err
				}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Kueue instance was not created successfully")
			}

			Eventually(func() error {
				podItems, err := kubeClient.CoreV1().Pods(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
				if err != nil {
					klog.Errorf("Unable to list pods: %v", err)
					return nil
				}
				for _, pod := range podItems.Items {
					if !strings.HasPrefix(pod.Name, "kueue-") {
						continue
					}
					klog.Infof("Checking pod: %v, phase: %v, deletionTS: %v\n", pod.Name, pod.Status.Phase, pod.GetDeletionTimestamp())
					if pod.Status.Phase == corev1.PodRunning && pod.GetDeletionTimestamp() == nil && pod.Status.ContainerStatuses[0].Ready {
						return nil
					}
				}
				return fmt.Errorf("pod is not ready")
			}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue pod failed to be ready")
		})

	})
})

func applyKueueConfig(ctx context.Context, config ssv1.KueueConfiguration, kClient *kubernetes.Clientset) {
	kueueClientset := clients.KueueClient
	By("Feching Kueue Instance")
	kueueInstance, err := kueueClientset.KueueV1().Kueues().Get(ctx, "cluster", metav1.GetOptions{})
	Expect(err).ToNot(HaveOccurred(), "Failed to fetch Kueue instance")

	configChanged := !equality.Semantic.DeepEqual(kueueInstance.Spec.Config, config)

	oldCM, err := kClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
	Expect(err).ToNot(HaveOccurred(), "Failed to fetch kueue-manager-config ConfigMap")
	oldConfigData := oldCM.Data["controller_manager_config.yaml"]

	kueueInstance.Spec.Config = config
	By("Updating Kueue config")
	_, err = kueueClientset.KueueV1().Kueues().Update(ctx, kueueInstance, metav1.UpdateOptions{})
	Expect(err).ToNot(HaveOccurred(), "Failed to update Kueue config")

	// Only wait for the ConfigMap to change when the config actually changed.
	// Compare rendered ConfigMap content (not CR spec equality) because the
	// operator normalizes defaults and the ResyncEvery(5m) can delay propagation.
	if configChanged {
		By("Waiting for kueue-manager-config ConfigMap content to change")
		Eventually(func() error {
			cm, err := kClient.CoreV1().ConfigMaps(testutils.OperatorNamespace).Get(ctx, "kueue-manager-config", metav1.GetOptions{})
			if err != nil {
				return fmt.Errorf("unable to fetch ConfigMap: %v", err)
			}
			data, ok := cm.Data["controller_manager_config.yaml"]
			if !ok {
				return fmt.Errorf("controller_manager_config.yaml key missing from ConfigMap")
			}
			if data == oldConfigData {
				return fmt.Errorf("ConfigMap content has not changed yet")
			}
			return nil
		}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue-manager-config ConfigMap did not update after CR change")
	} else {
		By("Skipping ConfigMap content-change wait as config is unchanged")
	}

	Eventually(func() error {
		managerDeployment, err := kClient.AppsV1().Deployments(testutils.OperatorNamespace).Get(ctx, "kueue-controller-manager", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("Unable to fetch manager deployment: %v", err)
		}
		By(fmt.Sprintf("Checking if deployment replicas: %v matches amount of ready replicas: %v", managerDeployment.Status.Replicas, managerDeployment.Status.ReadyReplicas))
		if managerDeployment.Status.ReadyReplicas == managerDeployment.Status.Replicas {
			return nil
		}
		return fmt.Errorf("deployment is not ready")
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue-controller-manager deployment failed to be ready")

	// Wait for webhook configurations to be created/updated
	By("Waiting for webhook configurations to exist")
	Eventually(func() error {
		_, err := kClient.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(ctx, "kueue-mutating-webhook-configuration", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("mutating webhook configuration not found: %w", err)
		}
		_, err = kClient.AdmissionregistrationV1().ValidatingWebhookConfigurations().Get(ctx, "kueue-validating-webhook-configuration", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("validating webhook configuration not found: %w", err)
		}
		return nil
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "webhook configurations not found")

	waitForWebhookReady(ctx, kClient)

	// After redeployment, CRD conversion webhooks may be temporarily unreachable
	// causing the API server to return 404 for kueue resource types. Wait until
	// the CRDs are actually servable before returning.
	By("Verifying kueue CRDs are servable")
	Eventually(func() error {
		_, err := clients.UpstreamKueueClient.KueueV1beta2().ClusterQueues().List(ctx, metav1.ListOptions{Limit: 1})
		return err
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue CRDs not servable after reconfiguration")
}

// waitForWebhookReady waits for the webhook to be ready by attempting to create a test job
func waitForWebhookReady(ctx context.Context, kubeClient *kubernetes.Clientset) {
	By("Waiting for webhook to handle requests successfully")

	// Track consecutive successes to ensure webhook is stable
	consecutiveSuccesses := 0
	requiredSuccesses := 3

	Eventually(func() error {
		// First, verify webhook service endpoints exist and are not empty
		endpointSlices, err := kubeClient.DiscoveryV1().EndpointSlices(testutils.OperatorNamespace).List(
			ctx,
			metav1.ListOptions{
				LabelSelector: "kubernetes.io/service-name=kueue-webhook-service",
			},
		)
		if err != nil {
			consecutiveSuccesses = 0
			return fmt.Errorf("webhook service endpointslices not found: %w", err)
		}

		// Check if there are at least 2 ready endpoints
		readyEndpointCount := 0
		for _, slice := range endpointSlices.Items {
			for _, endpoint := range slice.Endpoints {
				if endpoint.Conditions.Ready != nil && *endpoint.Conditions.Ready {
					readyEndpointCount++
				}
			}
		}
		if readyEndpointCount < 2 {
			consecutiveSuccesses = 0
			return fmt.Errorf("webhook service has %d ready endpoints, need 2", readyEndpointCount)
		}

		// Create a test job to verify webhook responds
		testJob := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				GenerateName: "webhook-test-",
				Namespace:    testutils.OperatorNamespace,
			},
			Spec: batchv1.JobSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers: []corev1.Container{
							{
								Name:    "test",
								Image:   "busybox",
								Command: []string{"true"},
							},
						},
					},
				},
			},
		}

		// Try to create the job - if webhook responds (success or rejection), it's ready
		job, err := kubeClient.BatchV1().Jobs(testutils.OperatorNamespace).Create(ctx, testJob, metav1.CreateOptions{})
		if err == nil {
			// Webhook responded successfully - clean up the test job
			klog.Infof("Webhook test successful, cleaning up test job: %s", job.Name)
			_ = kubeClient.BatchV1().Jobs(testutils.OperatorNamespace).Delete(ctx, job.Name, metav1.DeleteOptions{
				PropagationPolicy: func() *metav1.DeletionPropagation {
					p := metav1.DeletePropagationBackground
					return &p
				}(),
			})
			consecutiveSuccesses++
			if consecutiveSuccesses >= requiredSuccesses {
				klog.Infof("Webhook stable after %d consecutive successes", consecutiveSuccesses)
				return nil
			}
			klog.Infof("Webhook success %d/%d", consecutiveSuccesses, requiredSuccesses)
			return fmt.Errorf("waiting for webhook stability (%d/%d successes)", consecutiveSuccesses, requiredSuccesses)
		}

		// Reset counter on any error
		consecutiveSuccesses = 0

		// If error is a webhook timeout/connection error, webhook is not ready
		if strings.Contains(err.Error(), "failed calling webhook") ||
			strings.Contains(err.Error(), "failed to call webhook") ||
			strings.Contains(err.Error(), "context deadline exceeded") ||
			strings.Contains(err.Error(), "connection refused") {
			klog.Infof("Webhook not ready yet: %v", err)
			return fmt.Errorf("webhook not responding: %w", err)
		}

		// Any other error (validation, etc.) means webhook is responding
		klog.Infof("Webhook is responding (returned error: %v)", err)
		consecutiveSuccesses++
		if consecutiveSuccesses >= requiredSuccesses {
			klog.Infof("Webhook stable after %d consecutive successes", consecutiveSuccesses)
			return nil
		}
		klog.Infof("Webhook success %d/%d", consecutiveSuccesses, requiredSuccesses)
		return fmt.Errorf("waiting for webhook stability (%d/%d successes)", consecutiveSuccesses, requiredSuccesses)
	}, testutils.OperatorReadyTime, 3*time.Second).Should(Succeed(), "webhook failed to respond to requests")
}

func validateWebhookConfig(kubeClient *kubernetes.Clientset, labelKey, labelValue, framework string) {
	ctx := context.TODO()
	// avoid matching on two of same names like job and jobset.
	stringToMatch := framework + ".kb.io"
	validateWebhook := func(webhooks *admissionregistrationv1.ValidatingWebhookConfiguration) {
		found := false
		for _, webhook := range webhooks.Webhooks {
			if strings.Contains(webhook.Name, stringToMatch) && strings.Contains(webhook.Name, ".kb.io") {
				found = true
				Expect(webhook.NamespaceSelector).NotTo(BeNil(),
					"NamespaceSelector is nil for webhook %s", webhook.Name)
				Expect(webhook.NamespaceSelector.MatchExpressions).To(
					ContainElement(metav1.LabelSelectorRequirement{
						Key:      labelKey,
						Operator: metav1.LabelSelectorOpIn,
						Values:   []string{labelValue},
					}),
					"Webhook %s missing required namespace selector", webhook.Name)
			}
		}

		Expect(found).To(BeTrue(), "No validating webhook found for framework %s", stringToMatch)
	}

	mutatingWebhook := func(webhooks *admissionregistrationv1.MutatingWebhookConfiguration) {
		found := false
		for _, webhook := range webhooks.Webhooks {
			if strings.Contains(webhook.Name, stringToMatch) && strings.Contains(webhook.Name, ".kb.io") {
				found = true
				Expect(webhook.NamespaceSelector).NotTo(BeNil(),
					"NamespaceSelector is nil for webhook %s", webhook.Name)
				Expect(webhook.NamespaceSelector.MatchExpressions).To(
					ContainElement(metav1.LabelSelectorRequirement{
						Key:      labelKey,
						Operator: metav1.LabelSelectorOpIn,
						Values:   []string{labelValue},
					}),
					"Webhook %s missing required namespace selector", webhook.Name)
			}
		}
		Expect(found).To(BeTrue(), "No mutating webhook found for framework %s", stringToMatch)
	}

	vwh, err := kubeClient.AdmissionregistrationV1().ValidatingWebhookConfigurations().Get(ctx, "kueue-validating-webhook-configuration", metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())
	validateWebhook(vwh)

	mwh, err := kubeClient.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(ctx, "kueue-mutating-webhook-configuration", metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())
	mutatingWebhook(mwh)
}

func fetchWorkload(kueueClient *upstreamkueueclient.Clientset, namespace, uid string) {
	ctx := context.TODO()
	Eventually(func() error {
		workloads, err := kueueClient.KueueV1beta2().Workloads(namespace).List(ctx, metav1.ListOptions{
			LabelSelector: fmt.Sprintf("kueue.x-k8s.io/job-uid=%s", uid),
		})
		if err != nil {
			return err
		}
		if len(workloads.Items) == 0 {
			return fmt.Errorf("no workload found")
		}
		return nil
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed())
}

func verifyWorkloadCreated(kueueClient *upstreamkueueclient.Clientset, namespace, uid string) string {
	ctx := context.TODO()
	By(fmt.Sprintf("verifying workload created in namespace %s and uid %s", namespace, uid))
	// Verify that a Workload with the expected label is created and admitted
	var workload *kueuev1beta2.Workload
	Eventually(func() error {
		workloads, err := kueueClient.KueueV1beta2().Workloads(namespace).List(ctx, metav1.ListOptions{
			LabelSelector: fmt.Sprintf("kueue.x-k8s.io/job-uid=%s", uid),
		})
		if err != nil {
			return err
		}
		if len(workloads.Items) > 0 {
			workload = &workloads.Items[0]
			return nil
		}

		// If not found by job-uid label, look for workloads by ownerReference (for StatefulSets)
		allWorkloads, err := kueueClient.KueueV1beta2().Workloads(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return err
		}

		for _, wl := range allWorkloads.Items {
			for _, ownerRef := range wl.OwnerReferences {
				if ownerRef.UID == types.UID(uid) {
					workload = &wl

					return nil
				}
			}
		}

		return fmt.Errorf("no workload found in namespace %s with uid %s", namespace, uid)
	}, testutils.WorkloadTimeout, testutils.WorkloadPoll).Should(Succeed())

	Eventually(func() error {
		updatedWorkload, err := kueueClient.KueueV1beta2().Workloads(namespace).Get(ctx, workload.Name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		// Accept workloads that are either admitted or finished (which means they were admitted and completed)
		if apimeta.IsStatusConditionTrue(updatedWorkload.Status.Conditions, kueuev1beta2.WorkloadAdmitted) ||
			apimeta.IsStatusConditionTrue(updatedWorkload.Status.Conditions, kueuev1beta2.WorkloadFinished) {
			return nil
		}
		return fmt.Errorf("workload %s/%s not admitted or finished", namespace, workload.Name)
	}, testutils.WorkloadTimeout, testutils.WorkloadPoll).Should(Succeed(), func() string {
		return workloadAdmissionReport(kueueClient, namespace, workload)
	})
	return workload.Name
}

// workloadAdmissionReport explains, at failure time, why a Workload did not become
// admitted: the Workload conditions plus the state of the ClusterQueue behind its
// LocalQueue. It is passed as a lazily-evaluated Eventually description, so it only
// runs when the assertion fails.
func workloadAdmissionReport(kueueClient *upstreamkueueclient.Clientset, namespace string, expected *kueuev1beta2.Workload) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wl, err := kueueClient.KueueV1beta2().Workloads(namespace).Get(ctx, expected.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Sprintf("failed to read workload %s/%s: %v", namespace, expected.Name, err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "workload %s/%s not admitted or finished after %s (queueName=%q priority=%v)",
		namespace, wl.Name, testutils.WorkloadTimeout, wl.Spec.QueueName, wl.Spec.Priority)
	for _, condition := range wl.Status.Conditions {
		fmt.Fprintf(&b, "\n  condition %s=%s reason=%q message=%q",
			condition.Type, condition.Status, condition.Reason, condition.Message)
	}
	if wl.Spec.QueueName == "" {
		return b.String()
	}

	localQueue, err := kueueClient.KueueV1beta2().LocalQueues(namespace).Get(ctx, string(wl.Spec.QueueName), metav1.GetOptions{})
	if err != nil {
		fmt.Fprintf(&b, "\n  localqueue %s/%s: %v", namespace, wl.Spec.QueueName, err)
		return b.String()
	}

	clusterQueue, err := kueueClient.KueueV1beta2().ClusterQueues().Get(ctx, string(localQueue.Spec.ClusterQueue), metav1.GetOptions{})
	if err != nil {
		fmt.Fprintf(&b, "\n  clusterqueue %s: %v", localQueue.Spec.ClusterQueue, err)
		return b.String()
	}
	fmt.Fprintf(&b, "\n  clusterqueue %s: admittedWorkloads=%d pendingWorkloads=%d reservingWorkloads=%d",
		clusterQueue.Name, clusterQueue.Status.AdmittedWorkloads,
		clusterQueue.Status.PendingWorkloads, clusterQueue.Status.ReservingWorkloads)
	for _, condition := range clusterQueue.Status.Conditions {
		fmt.Fprintf(&b, "\n  cq condition %s=%s reason=%q message=%q",
			condition.Type, condition.Status, condition.Reason, condition.Message)
	}
	return b.String()
}

func deployOperand() error {
	ssClient := clients.KueueClient

	ctx, cancelFnc := context.WithCancel(context.TODO())
	defer cancelFnc()

	Eventually(func() error {
		klog.Infof("Creating Kueue instance")
		requiredSS := testutils.NewKueueDefault()
		_, err := ssClient.KueueV1().Kueues().Create(ctx, requiredSS.GetKueue(), metav1.CreateOptions{})
		if err != nil {
			if apierrors.IsAlreadyExists(err) {
				return nil
			}
			return err
		}
		return nil
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Kueue instance should be deployed")

	Eventually(func() error {
		ctx := context.TODO()
		podItems, err := kubeClient.CoreV1().Pods(testutils.OperatorNamespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			klog.Errorf("Unable to list pods: %v", err)
			return nil
		}
		for _, pod := range podItems.Items {
			if !strings.HasPrefix(pod.Name, "kueue-controller-manager") {
				continue
			}
			klog.Infof("Checking pod: %v, phase: %v, deletionTS: %v\n", pod.Name, pod.Status.Phase, pod.GetDeletionTimestamp())
			if pod.Status.Phase == corev1.PodRunning && pod.GetDeletionTimestamp() == nil && pod.Status.ContainerStatuses[0].Ready {
				return nil
			}
		}
		return fmt.Errorf("pod is not ready")
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "kueue pod failed to be ready")

	// Wait for all Kueue CRDs to be registered
	By("Waiting for all Kueue CRDs to be registered")
	requiredCRDs := []string{
		"clusterqueues.kueue.x-k8s.io",
		"cohorts.kueue.x-k8s.io",
		"localqueues.kueue.x-k8s.io",
		"multikueueconfigs.kueue.x-k8s.io",
		"provisioningrequestconfigs.kueue.x-k8s.io",
		"resourceflavors.kueue.x-k8s.io",
		"topologies.kueue.x-k8s.io",
		"workloadpriorityclasses.kueue.x-k8s.io",
		"workloads.kueue.x-k8s.io",
	}

	Eventually(func() error {
		ctx := context.TODO()
		crdList, err := clients.APIExtClient.CustomResourceDefinitions().List(ctx, metav1.ListOptions{})
		if err != nil {
			return fmt.Errorf("failed to list CRDs: %w", err)
		}

		// Create a map of found CRDs
		foundCRDs := make(map[string]bool)
		for _, crd := range crdList.Items {
			foundCRDs[crd.Name] = true
		}

		// Check all required CRDs are present
		var missingCRDs []string
		for _, requiredCRD := range requiredCRDs {
			if !foundCRDs[requiredCRD] {
				missingCRDs = append(missingCRDs, requiredCRD)
			}
		}

		if len(missingCRDs) > 0 {
			return fmt.Errorf("missing Kueue CRDs: %v", missingCRDs)
		}

		// Verify all CRDs are established (ready to accept requests)
		for _, requiredCRD := range requiredCRDs {
			crd, err := clients.APIExtClient.CustomResourceDefinitions().Get(ctx, requiredCRD, metav1.GetOptions{})
			if err != nil {
				return fmt.Errorf("failed to get CRD %s: %w", requiredCRD, err)
			}

			// Check if CRD is established
			established := false
			for _, condition := range crd.Status.Conditions {
				if condition.Type == apiextensionsv1.Established && condition.Status == apiextensionsv1.ConditionTrue {
					established = true
					break
				}
			}

			if !established {
				return fmt.Errorf("CRD %s is not established yet", requiredCRD)
			}
		}

		klog.Infof("All %d Kueue CRDs are registered and established", len(requiredCRDs))
		return nil
	}, testutils.OperatorReadyTime, testutils.OperatorPoll).Should(Succeed(), "Kueue CRDs failed to be registered")

	waitForWebhookReady(ctx, kubeClient)

	return nil
}

func Kexecute(ctx context.Context, restConfig *rest.Config, kubeClient kubernetes.Interface, namespace, podName, containerName string, command []string) ([]byte, []byte, error) {
	var out, outErr bytes.Buffer

	req := kubeClient.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Command:   command,
			Container: containerName,
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(restConfig, "POST", req.URL())
	if err != nil {
		return nil, nil, err
	}
	if err = executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdout: &out, Stderr: &outErr}); err != nil {
		return nil, nil, err
	}

	return out.Bytes(), outErr.Bytes(), nil
}
