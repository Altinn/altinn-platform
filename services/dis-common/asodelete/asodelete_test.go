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

// deleteClient is a fake client. For each request to delete an object, it
// records the policy that the stored object has at that time. If before is not
// nil, deleteClient calls it before each of these requests. If before returns
// an error, the request returns the same error.
type deleteClient struct {
	*recorder
	t        *testing.T
	before   func() error
	policies []string
}

// newDeleteClient returns a deleteClient that has a rule group with policy, the
// UID "old" and finalizers in its store.
func newDeleteClient(t *testing.T, policy annotations.ReconcilePolicyValue, finalizers ...string) *deleteClient {
	t.Helper()

	obj := ruleGroup(policyAnnotation(policy), finalizers...)
	obj.UID = "old"
	return &deleteClient{t: t, recorder: newRecorder(t, nil, obj)}
}

// newObject returns a rule group with the same name and the UID "new".
func newObject() *alertsv1.PrometheusRuleGroup {
	obj := ruleGroup(policyAnnotation(manage))
	obj.UID = "new"
	return obj
}

// readsWith returns a client that calls get for each request to read an object.
func (c *deleteClient) readsWith(get func(client.Client, client.ObjectKey, client.Object) error) client.Client {
	return interceptor.NewClient(c.Client.(client.WithWatch), interceptor.Funcs{Get: func(
		_ context.Context, stored client.WithWatch, key client.ObjectKey, obj client.Object, _ ...client.GetOption,
	) error {
		return get(stored, key, obj)
	}})
}

func (c *deleteClient) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	stored := &alertsv1.PrometheusRuleGroup{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(obj), stored); client.IgnoreNotFound(err) != nil {
		c.t.Fatalf("read the object: %v", err)
	}
	c.policies = append(c.policies, stored.Annotations[annotations.ReconcilePolicy])
	if c.before != nil {
		if err := c.before(); err != nil {
			return err
		}
	}
	return c.recorder.Delete(ctx, obj, opts...)
}

func (c *deleteClient) checkPolicies(want ...annotations.ReconcilePolicyValue) {
	c.t.Helper()

	if !slices.EqualFunc(want, c.policies, func(want annotations.ReconcilePolicyValue, got string) bool {
		return string(want) == got
	}) {
		c.t.Fatalf("policies at the requests to delete = %q, want %q", c.policies, want)
	}
}

func (c *deleteClient) checkNotDeleted() {
	c.t.Helper()

	if stored := read(c.t, c); !stored.DeletionTimestamp.IsZero() {
		c.t.Fatal("the stored object has a deletion timestamp")
	}
}

func TestEnsureDeleted(t *testing.T) {
	t.Parallel()

	c := newDeleteClient(t, manage)
	obj := read(t, c)
	for _, call := range []string{"the object exists", "the object does not exist"} {
		if deleted, err := EnsureDeleted(t.Context(), c, c, obj, detach); err != nil || !deleted {
			t.Fatalf("%s: EnsureDeleted() = %t, %v, want true", call, deleted, err)
		}
	}
	c.checkPolicies(detach)
}

func TestEnsureDeletedMissingObject(t *testing.T) {
	t.Parallel()

	t.Run("the object disappears after the patch", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, detach)
		c.before = func() error { return c.recorder.Delete(t.Context(), ruleGroup(nil)) }
		if deleted, err := EnsureDeleted(t.Context(), c, c, read(t, c), detach); err != nil || !deleted {
			t.Fatalf("EnsureDeleted() = %t, %v, want true", deleted, err)
		}
	})
	// The function did not write the policy, so it must not delete the object.
	t.Run("only the patch does not find the object", func(t *testing.T) {
		t.Parallel()

		notFound := apierrors.NewNotFound(schema.GroupResource{}, testName)
		c := &deleteClient{t: t, recorder: newRecorder(t, func(client.Object) error { return notFound },
			ruleGroup(policyAnnotation(manage)))}
		if deleted, err := EnsureDeleted(t.Context(), c, c, read(t, c), detach); err != nil || deleted {
			t.Fatalf("EnsureDeleted() = %t, %v, want false", deleted, err)
		}
		c.checkPolicies()
		c.checkNotDeleted()
	})
}

// The finalizer of ASO keeps the object until Azure deletes the resource. ASO
// changes the object during this time.
func TestEnsureDeletedObjectWithFinalizer(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		stored, policy, want annotations.ReconcilePolicyValue
	}{
		"manage changes to detach": {stored: manage, policy: detach, want: detach},
		"detach changes to manage": {stored: detach, policy: manage, want: manage},
		"skip does not change":     {stored: skip, policy: detach, want: skip},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newDeleteClient(t, tt.stored, otherFinalizer)
			for range 2 {
				if deleted, err := EnsureDeleted(t.Context(), c, c, read(t, c), tt.policy); err != nil || deleted {
					t.Fatalf("EnsureDeleted() = %t, %v, want false", deleted, err)
				}
				if read(t, c).DeletionTimestamp.IsZero() {
					t.Fatal("the stored object has no deletion timestamp")
				}
				update(t, c, func(obj *alertsv1.PrometheusRuleGroup) { obj.Annotations[otherAnnotation] += otherValue })
			}
			c.checkPolicies(tt.want)

			last := read(t, c)
			if err := RemoveFinalizer(t.Context(), c, last.DeepCopy(), otherFinalizer); err != nil {
				t.Fatalf("remove the finalizer of ASO: %v", err)
			}
			if deleted, err := EnsureDeleted(t.Context(), c, c, last, tt.policy); err != nil || !deleted {
				t.Fatalf("EnsureDeleted() = %t, %v, want true", deleted, err)
			}
			c.checkPolicies(tt.want)
		})
	}
}

// A person deletes the ASO object before the team changes the deletion policy.
func TestEnsureDeletedWritesPolicyToObjectInDeletion(t *testing.T) {
	t.Parallel()

	c := newDeleteClient(t, manage, otherFinalizer)
	if err := c.recorder.Delete(t.Context(), ruleGroup(nil)); err != nil {
		t.Fatalf("delete the object: %v", err)
	}
	if deleted, err := EnsureDeleted(t.Context(), c, c, read(t, c), detach); err != nil || deleted {
		t.Fatalf("EnsureDeleted() = %t, %v, want false", deleted, err)
	}
	c.checkPolicies()
	if got := read(t, c).Annotations; !maps.Equal(policyAnnotation(detach), got) {
		t.Fatalf("stored annotations = %v, want %v", got, policyAnnotation(detach))
	}
}

func TestEnsureDeletedConflict(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, c *deleteClient, old client.Object) {
		t.Helper()

		// The second call has the same object, so it must give the same result.
		for range 2 {
			if deleted, err := EnsureDeleted(t.Context(), c, c, old, detach); deleted || !apierrors.IsConflict(err) {
				t.Fatalf("EnsureDeleted() = %t, %v, want false and a conflict", deleted, err)
			}
			c.checkNotDeleted()
		}
	}
	changePolicy := func(obj *alertsv1.PrometheusRuleGroup) {
		obj.Annotations = policyAnnotation(manage)
		obj.Labels = map[string]string{"version": obj.ResourceVersion}
	}

	t.Run("the object changes before the patch", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, detach)
		old := read(t, c)
		update(t, c, changePolicy)
		check(t, c, old)
		c.checkPolicies()
	})
	t.Run("the object changes after the patch", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, detach)
		c.before = func() error {
			update(t, c, changePolicy)
			return nil
		}
		check(t, c, read(t, c))
		c.checkPolicies(detach)
	})
	t.Run("the object changes during the deletion", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, manage, otherFinalizer)
		if err := c.recorder.Delete(t.Context(), ruleGroup(nil)); err != nil {
			t.Fatalf("delete the object: %v", err)
		}
		old := read(t, c)
		update(t, c, changePolicy)
		if deleted, err := EnsureDeleted(t.Context(), c, c, old, detach); deleted || !apierrors.IsConflict(err) {
			t.Fatalf("EnsureDeleted() = %t, %v, want false and a conflict", deleted, err)
		}
	})
	t.Run("a new object has the same name", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, detach)
		old := read(t, c)
		if err := c.recorder.Delete(t.Context(), ruleGroup(nil)); err != nil {
			t.Fatalf("delete the object: %v", err)
		}
		if err := c.Create(t.Context(), newObject()); err != nil {
			t.Fatalf("create the new object: %v", err)
		}
		check(t, c, old)
		c.checkPolicies()
	})
	// The caller must not get the new object in obj, because a second call can
	// then delete an object of a different owner.
	t.Run("a new object has the same name after the deletion", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, detach)
		old := read(t, c)
		apiReader := c.readsWith(func(stored client.Client, key client.ObjectKey, obj client.Object) error {
			if err := stored.Create(t.Context(), newObject()); err != nil {
				return err
			}
			return stored.Get(t.Context(), key, obj)
		})
		if deleted, err := EnsureDeleted(t.Context(), c, apiReader, old, detach); err != nil || deleted {
			t.Fatalf("EnsureDeleted() = %t, %v, want false", deleted, err)
		}
		check(t, c, old)
		c.checkPolicies(detach)
	})
}

func TestEnsureDeletedErrors(t *testing.T) {
	t.Parallel()

	forbidden := apierrors.NewForbidden(schema.GroupResource{}, testName, nil)
	tests := map[string]struct {
		patchErr, deleteErr, readErr error
		wantDeletes                  int
	}{
		"the API server refuses the patch":             {patchErr: forbidden},
		"the API server refuses the request to delete": {deleteErr: forbidden, wantDeletes: 1},
		"the API server refuses the request to read":   {readErr: forbidden, wantDeletes: 1},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newDeleteClient(t, manage, otherFinalizer)
			obj := read(t, c)
			c.recorder = newRecorder(t, func(client.Object) error { return tt.patchErr }, obj.DeepCopy())
			c.before = func() error { return tt.deleteErr }
			apiReader := c.readsWith(func(stored client.Client, key client.ObjectKey, obj client.Object) error {
				if tt.readErr != nil {
					return tt.readErr
				}
				return stored.Get(t.Context(), key, obj)
			})

			deleted, err := EnsureDeleted(t.Context(), c, apiReader, obj, detach)
			if deleted || !apierrors.IsForbidden(err) {
				t.Fatalf("EnsureDeleted() = %t, %v, want false and forbidden", deleted, err)
			}
			if len(c.policies) != tt.wantDeletes {
				t.Fatalf("requests to delete = %d, want %d", len(c.policies), tt.wantDeletes)
			}
		})
	}
	t.Run("the policy is not valid", func(t *testing.T) {
		t.Parallel()

		c := newDeleteClient(t, manage)
		if deleted, err := EnsureDeleted(t.Context(), c, c, read(t, c), skip); deleted || err == nil {
			t.Fatalf("EnsureDeleted() = %t, %v, want false and an error", deleted, err)
		}
		c.checkPolicies()
		c.checkNotDeleted()
	})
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
