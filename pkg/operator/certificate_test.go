package operator

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/openshift/library-go/pkg/operator/events"
	"github.com/openshift/library-go/pkg/operator/resource/resourceapply"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/utils/clock"

	kueuev1 "github.com/openshift/kueue-operator/pkg/apis/kueueoperator/v1"
)

var certificateGVR = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}

// TestManageCertificateCRPrivateKey checks that every Certificate the operator
// creates asks cert-manager for an ECDSA P-384 key with rotationPolicy Always,
// both on a fresh install and when an operator upgrade finds a Certificate
// created by an older version without a privateKey section.
func TestManageCertificateCRPrivateKey(t *testing.T) {
	const namespace = "openshift-kueue-operator"
	wantPrivateKey := map[string]interface{}{
		"algorithm":      "ECDSA",
		"size":           int64(384),
		"rotationPolicy": "Always",
	}
	dnsNames := []interface{}{"kueue-webhook-service." + namespace + ".svc"}

	oldCertificate := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "cert-manager.io/v1",
		"kind":       "Certificate",
		"metadata":   map[string]interface{}{"name": "webhook-cert", "namespace": namespace},
		"spec": map[string]interface{}{
			"dnsNames":   dnsNames,
			"issuerRef":  map[string]interface{}{"kind": "Issuer", "name": "selfsigned"},
			"secretName": "kueue-webhook-server-cert",
		},
	}}

	for name, existing := range map[string][]runtime.Object{
		"fresh install": nil,
		"upgrade":       {oldCertificate},
	} {
		t.Run(name, func(t *testing.T) {
			client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
				map[schema.GroupVersionResource]string{certificateGVR: "CertificateList"}, existing...)
			c := &TargetConfigReconciler{
				dynamicClient:     client,
				resourceCache:     resourceapply.NewResourceCache(),
				eventRecorder:     events.NewInMemoryRecorder("test", clock.RealClock{}),
				operatorNamespace: namespace,
			}
			kueue := &kueuev1.Kueue{ObjectMeta: metav1.ObjectMeta{Name: "cluster", UID: "uid"}}

			if _, _, err := c.manageCertificateCR(t.Context(), kueue, dnsNames, "", "kueue-webhook-server-cert", "webhook-cert"); err != nil {
				t.Fatalf("manageCertificateCR: %v", err)
			}

			got, err := client.Resource(certificateGVR).Namespace(namespace).Get(t.Context(), "webhook-cert", metav1.GetOptions{})
			if err != nil {
				t.Fatalf("Certificate not found: %v", err)
			}
			privateKey, found, err := unstructured.NestedMap(got.Object, "spec", "privateKey")
			if err != nil || !found {
				t.Fatalf("spec.privateKey not set (found=%v, err=%v)", found, err)
			}
			if diff := cmp.Diff(wantPrivateKey, privateKey); diff != "" {
				t.Errorf("unexpected spec.privateKey (-want,+got):\n%s", diff)
			}
		})
	}
}
