package asodelete

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

const (
	testNamespace   = "team-a"
	testName        = "app-one"
	testFinalizer   = "team-a.example.com/finalizer"
	otherFinalizer  = "team-a.example.com/other"
	otherAnnotation = "team-a.example.com/note"
	otherValue      = "keep"

	manage = annotations.ReconcilePolicyManage
	detach = annotations.ReconcilePolicyDetachOnDelete
	skip   = annotations.ReconcilePolicySkip
)

// recorder is a fake client that records the body of each patch.
type recorder struct {
	client.Client
	patches []string
}

// newRecorder returns a recorder with objs in its store. If before is not nil,
// the recorder calls it before each patch. If before returns an error, the patch
// returns the same error.
func newRecorder(t *testing.T, before func(client.Object) error, objs ...client.Object) *recorder {
	t.Helper()

	scheme := runtime.NewScheme()
	if err := alertsv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add the ASO types to the scheme: %v", err)
	}
	r := &recorder{}
	r.Client = fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).
		WithInterceptorFuncs(interceptor.Funcs{Patch: func(
			ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption,
		) error {
			data, err := patch.Data(obj)
			if err != nil {
				return err
			}
			r.patches = append(r.patches, string(data))
			if before != nil {
				if err := before(obj); err != nil {
					return err
				}
			}
			return c.Patch(ctx, obj, patch, opts...)
		}}).Build()
	return r
}

func ruleGroup(values map[string]string, finalizers ...string) *alertsv1.PrometheusRuleGroup {
	location := "norwayeast"
	return &alertsv1.PrometheusRuleGroup{
		ObjectMeta: metav1.ObjectMeta{
			Name: testName, Namespace: testNamespace, Annotations: values, Finalizers: finalizers,
		},
		Spec: alertsv1.PrometheusRuleGroup_Spec{Location: &location},
	}
}

func read(t *testing.T, c client.Client) *alertsv1.PrometheusRuleGroup {
	t.Helper()

	obj := &alertsv1.PrometheusRuleGroup{}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(ruleGroup(nil)), obj); err != nil {
		t.Fatalf("read the object: %v", err)
	}
	return obj
}

// update changes the stored object, so that each earlier copy is old.
func update(t *testing.T, c client.Client, change func(*alertsv1.PrometheusRuleGroup)) {
	t.Helper()

	obj := read(t, c)
	change(obj)
	if err := c.Update(t.Context(), obj); err != nil {
		t.Fatalf("update the object: %v", err)
	}
}

func checkPatches(t *testing.T, r *recorder, want ...string) {
	t.Helper()

	if !slices.Equal(want, r.patches) {
		t.Fatalf("patches mismatch\nwant: %q\ngot:  %q", want, r.patches)
	}
}

func policyAnnotation(policy annotations.ReconcilePolicyValue) map[string]string {
	return map[string]string{annotations.ReconcilePolicy: string(policy)}
}

func TestReconcilePolicy(t *testing.T) {
	t.Parallel()

	type deletionPolicy string
	for policy, want := range map[deletionPolicy]annotations.ReconcilePolicyValue{
		"Delete":  manage,
		"Retain":  detach,
		"":        detach,
		"delete":  detach,
		"Unknown": detach,
	} {
		if got := ReconcilePolicy(policy); got != want {
			t.Errorf("ReconcilePolicy(%q) = %q, want %q", policy, got, want)
		}
	}
}

func TestWriteReconcilePolicy(t *testing.T) {
	t.Parallel()

	withPolicy := func(policy annotations.ReconcilePolicyValue) string {
		return fmt.Sprintf(`{"metadata":{"annotations":{%q:%q},"resourceVersion":"999"}}`,
			annotations.ReconcilePolicy, policy)
	}
	// A patch with noChange changes no field. The API server only compares the
	// version.
	const noChange = `{"metadata":{"resourceVersion":"999"}}`
	tests := map[string]struct {
		stored map[string]string
		policy annotations.ReconcilePolicyValue
		patch  string
		want   annotations.ReconcilePolicyValue
	}{
		"no annotations": {policy: detach, patch: withPolicy(detach)},
		"other annotation": {
			stored: map[string]string{otherAnnotation: otherValue}, policy: manage,
			patch: withPolicy(manage),
		},
		"manage to detach":        {stored: policyAnnotation(manage), policy: detach, patch: withPolicy(detach)},
		"detach to manage":        {stored: policyAnnotation(detach), policy: manage, patch: withPolicy(manage)},
		"no change of the policy": {stored: policyAnnotation(detach), policy: detach, patch: noChange},
		"skip stays for detach":   {stored: policyAnnotation(skip), policy: detach, patch: noChange, want: skip},
		"skip stays for manage":   {stored: policyAnnotation(skip), policy: manage, patch: noChange, want: skip},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want := policyAnnotation(cmp.Or(tt.want, tt.policy))
			if value, ok := tt.stored[otherAnnotation]; ok {
				want[otherAnnotation] = value
			}
			r := newRecorder(t, nil, ruleGroup(tt.stored))
			obj := read(t, r)
			if err := WriteReconcilePolicy(t.Context(), r, obj, tt.policy); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkPatches(t, r, tt.patch)
			stored := read(t, r)
			if !maps.Equal(want, stored.Annotations) {
				t.Fatalf("stored annotations = %v, want %v", stored.Annotations, want)
			}
			if obj.ResourceVersion != stored.ResourceVersion {
				t.Fatalf("obj has the version %q, want the stored version %q", obj.ResourceVersion, stored.ResourceVersion)
			}
		})
	}
}

// The old copy has the policy that the caller wants, but the stored object does
// not. Without the patch, the caller does not see the difference.
func TestWriteReconcilePolicyConflict(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		old, stored, policy annotations.ReconcilePolicyValue
	}{
		"the old copy has a different policy": {old: detach, stored: skip, policy: manage},
		"the old copy has the policy":         {old: detach, stored: manage, policy: detach},
		"the old copy has skip":               {old: skip, stored: manage, policy: detach},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newRecorder(t, nil, ruleGroup(policyAnnotation(tt.old)))
			old := read(t, r)
			update(t, r, func(obj *alertsv1.PrometheusRuleGroup) { obj.Annotations = policyAnnotation(tt.stored) })

			if err := WriteReconcilePolicy(t.Context(), r, old, tt.policy); !apierrors.IsConflict(err) {
				t.Fatalf("error = %v, want a conflict", err)
			}
			if got := read(t, r).Annotations; !maps.Equal(policyAnnotation(tt.stored), got) {
				t.Fatalf("the conflict changed the stored annotations to %v", got)
			}
		})
	}
}

func TestWriteReconcilePolicyMissingObject(t *testing.T) {
	t.Parallel()

	r := newRecorder(t, nil, ruleGroup(nil))
	obj := read(t, r)
	if err := r.Delete(t.Context(), obj.DeepCopy()); err != nil {
		t.Fatalf("delete the object: %v", err)
	}
	if err := WriteReconcilePolicy(t.Context(), r, obj, detach); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ASO keeps its finalizer on the object until Azure deletes the resource. The
// operator can change the policy to detach-on-delete during this time, but not
// to manage.
func TestWriteReconcilePolicyObjectInDeletion(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		stored map[string]string
		policy annotations.ReconcilePolicyValue
		want   map[string]string
	}{
		"manage to detach":           {stored: policyAnnotation(manage), policy: detach, want: policyAnnotation(detach)},
		"detach stays for manage":    {stored: policyAnnotation(detach), policy: manage, want: policyAnnotation(detach)},
		"manage stays for manage":    {stored: policyAnnotation(manage), policy: manage, want: policyAnnotation(manage)},
		"no policy stays for manage": {policy: manage},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newRecorder(t, nil, ruleGroup(tt.stored, otherFinalizer))
			if err := r.Delete(t.Context(), ruleGroup(nil)); err != nil {
				t.Fatalf("delete the object: %v", err)
			}
			if err := WriteReconcilePolicy(t.Context(), r, read(t, r), tt.policy); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(r.patches) != 1 {
				t.Fatalf("patches = %q, want one patch", r.patches)
			}
			if got := read(t, r); got.DeletionTimestamp.IsZero() || !maps.Equal(tt.want, got.Annotations) {
				t.Fatalf("deletion timestamp = %v, annotations = %v, want %v",
					got.DeletionTimestamp, got.Annotations, tt.want)
			}
		})
	}
}

func TestWriteReconcilePolicyErrors(t *testing.T) {
	t.Parallel()

	t.Run("the API server refuses the patch", func(t *testing.T) {
		t.Parallel()

		r := newRecorder(t, func(client.Object) error {
			return apierrors.NewForbidden(schema.GroupResource{}, testName, nil)
		}, ruleGroup(nil))
		if err := WriteReconcilePolicy(t.Context(), r, read(t, r), detach); !apierrors.IsForbidden(err) {
			t.Fatalf("error = %v, want forbidden", err)
		}
	})
	for name, values := range map[string]map[string]string{
		"a webhook changes the policy": policyAnnotation(manage),
		"a webhook removes the policy": {otherAnnotation: otherValue},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newRecorder(t, func(obj client.Object) error {
				obj.SetAnnotations(values)
				return nil
			}, ruleGroup(nil))
			obj := read(t, r)
			if err := WriteReconcilePolicy(t.Context(), r, obj, detach); err == nil {
				t.Fatal("no error for a stored object without the policy")
			}
			if stored := read(t, r); !maps.Equal(values, stored.Annotations) ||
				!maps.Equal(values, obj.Annotations) || obj.ResourceVersion != stored.ResourceVersion {
				t.Fatalf("obj is not the stored object: %v, stored: %v", obj.Annotations, stored.Annotations)
			}
		})
	}
	for _, policy := range []annotations.ReconcilePolicyValue{"", skip, "Retain", "detach"} {
		t.Run(fmt.Sprintf("the policy %q is not valid", policy), func(t *testing.T) {
			t.Parallel()

			r := newRecorder(t, nil, ruleGroup(policyAnnotation(detach)))
			if err := WriteReconcilePolicy(t.Context(), r, read(t, r), policy); err == nil {
				t.Fatal("no error for a policy that is not valid")
			}
			checkPatches(t, r)
		})
	}
	t.Run("the caller did not read the object", func(t *testing.T) {
		t.Parallel()

		r := newRecorder(t, nil, ruleGroup(nil))
		if err := WriteReconcilePolicy(t.Context(), r, ruleGroup(nil), detach); err == nil {
			t.Fatal("no error for an object without a resource version")
		}
		checkPatches(t, r)
	})
}

func TestFinalizer(t *testing.T) {
	t.Parallel()

	const (
		finalizersPatch = `{"metadata":{"finalizers":[%s],"resourceVersion":"999"}}`
		both            = `"` + otherFinalizer + `","` + testFinalizer + `"`
	)
	type changeFunc = func(context.Context, client.Writer, client.Object, string) error
	tests := map[string]struct {
		change  changeFunc
		stored  []string
		want    []string
		patches []string
	}{
		"add": {
			change: AddFinalizer, stored: []string{otherFinalizer}, want: []string{otherFinalizer, testFinalizer},
			patches: []string{fmt.Sprintf(finalizersPatch, both)},
		},
		"add with no change": {
			change: AddFinalizer, stored: []string{testFinalizer}, want: []string{testFinalizer},
		},
		"remove": {
			change: RemoveFinalizer, stored: []string{otherFinalizer, testFinalizer}, want: []string{otherFinalizer},
			patches: []string{fmt.Sprintf(finalizersPatch, `"`+otherFinalizer+`"`)},
		},
		"remove with no change": {
			change: RemoveFinalizer, stored: []string{otherFinalizer}, want: []string{otherFinalizer},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newRecorder(t, nil, ruleGroup(nil, tt.stored...))
			obj := read(t, r)
			if err := tt.change(t.Context(), r, obj, testFinalizer); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkPatches(t, r, tt.patches...)
			stored := read(t, r)
			if !slices.Equal(tt.want, stored.Finalizers) {
				t.Fatalf("stored finalizers = %v, want %v", stored.Finalizers, tt.want)
			}
			if obj.ResourceVersion != stored.ResourceVersion {
				t.Fatalf("obj has the version %q, want the stored version %q", obj.ResourceVersion, stored.ResourceVersion)
			}
		})
	}
}

// The first patch fails, and the client clears the object, as it does when it
// cannot decode a response. A second call with the same object must send the
// patch again.
func TestSecondCallAfterError(t *testing.T) {
	t.Parallel()

	type call = func(context.Context, client.Writer, client.Object) error
	tests := map[string]struct {
		stored []string
		call   call
		check  func(*alertsv1.PrometheusRuleGroup) bool
	}{
		"WriteReconcilePolicy": {
			call: func(ctx context.Context, c client.Writer, obj client.Object) error {
				return WriteReconcilePolicy(ctx, c, obj, detach)
			},
			check: func(stored *alertsv1.PrometheusRuleGroup) bool {
				return maps.Equal(policyAnnotation(detach), stored.Annotations)
			},
		},
		"AddFinalizer": {
			call: func(ctx context.Context, c client.Writer, obj client.Object) error {
				return AddFinalizer(ctx, c, obj, testFinalizer)
			},
			check: func(stored *alertsv1.PrometheusRuleGroup) bool {
				return slices.Equal([]string{testFinalizer}, stored.Finalizers)
			},
		},
		"RemoveFinalizer": {
			stored: []string{otherFinalizer, testFinalizer},
			call: func(ctx context.Context, c client.Writer, obj client.Object) error {
				return RemoveFinalizer(ctx, c, obj, testFinalizer)
			},
			check: func(stored *alertsv1.PrometheusRuleGroup) bool {
				return slices.Equal([]string{otherFinalizer}, stored.Finalizers)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			r := newRecorder(t, func(obj client.Object) error {
				calls++
				if calls == 1 {
					*obj.(*alertsv1.PrometheusRuleGroup) = alertsv1.PrometheusRuleGroup{}
					return apierrors.NewServiceUnavailable("the first patch fails")
				}
				return nil
			}, ruleGroup(nil, tt.stored...))
			obj := read(t, r)

			if err := tt.call(t.Context(), r, obj); !apierrors.IsServiceUnavailable(err) {
				t.Fatalf("first call: error = %v, want service unavailable", err)
			}
			if stored := read(t, r); !reflect.DeepEqual(stored, obj) {
				t.Fatalf("the first call changed the object\nwant: %+v\ngot:  %+v", stored, obj)
			}
			if err := tt.call(t.Context(), r, obj); err != nil {
				t.Fatalf("second call: unexpected error: %v", err)
			}
			if len(r.patches) != 2 || r.patches[0] != r.patches[1] {
				t.Fatalf("patches = %q, want the same patch two times", r.patches)
			}
			if stored := read(t, r); !tt.check(stored) {
				t.Fatalf("the stored object does not have the change: annotations = %v, finalizers = %v",
					stored.Annotations, stored.Finalizers)
			}
		})
	}
}

func TestFinalizerConflict(t *testing.T) {
	t.Parallel()

	r := newRecorder(t, nil, ruleGroup(nil, testFinalizer))
	old := read(t, r)
	update(t, r, func(obj *alertsv1.PrometheusRuleGroup) { obj.Annotations = policyAnnotation(detach) })

	if err := AddFinalizer(t.Context(), r, old.DeepCopy(), otherFinalizer); !apierrors.IsConflict(err) {
		t.Errorf("AddFinalizer() error = %v, want a conflict", err)
	}
	if err := RemoveFinalizer(t.Context(), r, old.DeepCopy(), testFinalizer); !apierrors.IsConflict(err) {
		t.Errorf("RemoveFinalizer() error = %v, want a conflict", err)
	}
	if got := read(t, r).Finalizers; !slices.Equal([]string{testFinalizer}, got) {
		t.Errorf("the conflicts changed the stored finalizers to %v", got)
	}
}

// The object has a deletion timestamp, and testFinalizer is its last finalizer.
// When the test removes testFinalizer, the API server deletes the object. If the
// test then changes an old copy of the object, the result is a NotFound error.
func TestFinalizerMissingObject(t *testing.T) {
	t.Parallel()

	r := newRecorder(t, nil, ruleGroup(nil, testFinalizer))
	if err := r.Delete(t.Context(), ruleGroup(nil)); err != nil {
		t.Fatalf("delete the object: %v", err)
	}
	old := read(t, r)
	if err := RemoveFinalizer(t.Context(), r, old.DeepCopy(), testFinalizer); err != nil {
		t.Fatalf("RemoveFinalizer() unexpected error: %v", err)
	}

	if err := RemoveFinalizer(t.Context(), r, old.DeepCopy(), testFinalizer); !apierrors.IsNotFound(err) {
		t.Errorf("RemoveFinalizer() error = %v, want not found", err)
	}
	if err := AddFinalizer(t.Context(), r, old.DeepCopy(), otherFinalizer); !apierrors.IsNotFound(err) {
		t.Errorf("AddFinalizer() error = %v, want not found", err)
	}
}
