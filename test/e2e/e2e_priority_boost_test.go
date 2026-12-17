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

package e2e

import (
	"context"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/openshift/kueue-operator/test/e2e/testutils"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	kueuev1beta2 "sigs.k8s.io/kueue/apis/kueue/v1beta2"
)

// The operator enables the PriorityBoost feature gate for every cluster, so this
// suite changes no Kueue configuration. It proves the gate is live in the operand:
// Kueue honors spec.priorityBoost only when the gate is on, and stores the field
// without using it otherwise.
//
// Two jobs have the same priority and the ClusterQueue has room for one. With
// withinClusterQueue: LowerPriority, equal priorities never preempt each other,
// and the first job runs until cleanup. So the second job can start only if Kueue
// adds its boost to its priority.
var _ = Describe("Priority Boost", Label("priority-boost"), Ordered, func() {
	It("should let a boosted pending workload preempt a running workload of the same priority", func(ctx context.Context) {
		By("Creating Resource Flavor")
		resourceFlavor, cleanupResourceFlavor, err := testutils.NewResourceFlavor().WithGenerateName().CreateWithObject(ctx, clients.UpstreamKueueClient)
		Expect(err).NotTo(HaveOccurred(), "Failed to create resource flavor")
		DeferCleanup(cleanupResourceFlavor)

		By("Creating a ClusterQueue with room for one job and LowerPriority preemption")
		clusterQueue, cleanupClusterQueue, err := testutils.NewClusterQueue().
			WithGenerateName().
			WithCPU("250m").
			WithMemory("256Mi").
			WithFlavorName(resourceFlavor.Name).
			WithPreemption(kueuev1beta2.PreemptionPolicyLowerPriority).
			CreateWithObject(ctx, clients.UpstreamKueueClient)
		Expect(err).NotTo(HaveOccurred(), "Failed to create cluster queue")
		DeferCleanup(cleanupClusterQueue)

		namespace := &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				GenerateName: "priority-boost-",
				Labels: map[string]string{
					testutils.OpenShiftManagedLabel: trueLabelValue,
				},
			},
		}
		cleanupNamespace, err := testutils.CreateNamespace(kubeClient, namespace)
		Expect(err).NotTo(HaveOccurred(), "Failed to create namespace")
		DeferCleanup(cleanupNamespace)

		localQueue, cleanupLocalQueue, err := testutils.NewLocalQueue(namespace.Name, "local-queue").WithClusterQueue(clusterQueue.Name).CreateWithObject(ctx, clients.UpstreamKueueClient)
		Expect(err).NotTo(HaveOccurred(), "Failed to create local queue")
		DeferCleanup(cleanupLocalQueue)

		builder := testutils.NewTestResourceBuilder(namespace.Name, localQueue.Name)

		By("Creating a job that takes the whole quota")
		runningJob, err := kubeClient.BatchV1().Jobs(namespace.Name).Create(ctx, newPriorityBoostJob(builder, localQueue.Name), metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred(), "Failed to create running job")
		DeferCleanup(func(ctx context.Context) {
			testutils.CleanUpJob(ctx, kubeClient, runningJob.Namespace, runningJob.Name)
		})
		checkWorkloadCondition(ctx, namespace.Name, string(runningJob.UID), kueuev1beta2.WorkloadAdmitted, "running")

		By("Creating a second job with the same priority")
		boostedJob, err := kubeClient.BatchV1().Jobs(namespace.Name).Create(ctx, newPriorityBoostJob(builder, localQueue.Name), metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred(), "Failed to create boosted job")
		DeferCleanup(func(ctx context.Context) {
			testutils.CleanUpJob(ctx, kubeClient, boostedJob.Namespace, boostedJob.Name)
		})

		By("Verifying the second job stays pending while it has no boost")
		var boostedWorkloadName string
		Eventually(func(g Gomega) {
			workloads, err := clients.UpstreamKueueClient.KueueV1beta2().Workloads(namespace.Name).List(ctx, metav1.ListOptions{
				LabelSelector: fmt.Sprintf("kueue.x-k8s.io/job-uid=%s", boostedJob.UID),
			})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(workloads.Items).To(HaveLen(1), "no workload found for the boosted job")
			boostedWorkloadName = workloads.Items[0].Name
		}, testutils.OperatorReadyTime, testutils.ConsistentlyPoll).Should(Succeed())
		Consistently(func(g Gomega) {
			workload, err := clients.UpstreamKueueClient.KueueV1beta2().Workloads(namespace.Name).Get(ctx, boostedWorkloadName, metav1.GetOptions{})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(apimeta.IsStatusConditionTrue(workload.Status.Conditions, kueuev1beta2.WorkloadQuotaReserved)).To(BeFalse(),
				"a workload with the same priority and no boost should not preempt")
		}, testutils.ConsistentlyTimeout, testutils.ConsistentlyPoll).Should(Succeed())

		By("Setting a positive priorityBoost on the pending workload")
		_, err = clients.UpstreamKueueClient.KueueV1beta2().Workloads(namespace.Name).Patch(ctx, boostedWorkloadName,
			types.MergePatchType, []byte(`{"spec":{"priorityBoost":1}}`), metav1.PatchOptions{})
		Expect(err).NotTo(HaveOccurred(), "Failed to set priorityBoost")

		By("Verifying the running job was preempted")
		checkWorkloadCondition(ctx, namespace.Name, string(runningJob.UID), kueuev1beta2.WorkloadEvicted, "running")

		By("Verifying the boosted job workload is admitted")
		checkWorkloadCondition(ctx, namespace.Name, string(boostedJob.UID), kueuev1beta2.WorkloadAdmitted, "boosted")
	})
})

// newPriorityBoostJob returns a builder Job that takes the whole quota of the
// ClusterQueue in this suite, so only one of them fits at a time. The builder's
// container runs until the Job is deleted.
func newPriorityBoostJob(builder *testutils.TestResourceBuilder, queueName string) *batchv1.Job {
	job := builder.NewJob()
	job.Labels[testutils.QueueLabel] = queueName
	job.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceCPU] = resource.MustParse("250m")
	job.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceMemory] = resource.MustParse("128Mi")
	return job
}
