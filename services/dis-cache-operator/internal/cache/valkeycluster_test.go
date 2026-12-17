package cache

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	valkeyv1alpha1 "github.com/valkey-io/valkey-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
)

func newTestCache(mutate func(*cachev1alpha1.Cache)) *cachev1alpha1.Cache {
	testCache := &cachev1alpha1.Cache{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "app-one-cache",
			Namespace: "team-a",
		},
		Spec: cachev1alpha1.CacheSpec{
			Size:           cachev1alpha1.CacheSizeSmall,
			EvictionPolicy: cachev1alpha1.CacheEvictionNoEviction,
		},
	}
	if mutate != nil {
		mutate(testCache)
	}

	return testCache
}

func userByName(t *testing.T, cluster *valkeyv1alpha1.ValkeyCluster, name string) valkeyv1alpha1.ACLUserSpec {
	t.Helper()

	if cluster.Spec.ACL == nil {
		t.Fatal("acl: want set, got nil")
	}
	for _, user := range cluster.Spec.ACL.Users {
		if user.Name == name {
			return user
		}
	}
	t.Fatalf("user %q not found in %+v", name, cluster.Spec.ACL.Users)

	return valkeyv1alpha1.ACLUserSpec{}
}

func TestBuildValkeyClusterDefaults(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{})

	if cluster.Name != "app-one-cache" || cluster.Namespace != "team-a" {
		t.Fatalf("unexpected name/namespace: %s/%s", cluster.Namespace, cluster.Name)
	}
	if cluster.Labels[ManagedByLabel] != ManagedByValue {
		t.Errorf("missing managed-by label, got %v", cluster.Labels)
	}
	if cluster.Labels[CacheNameLabel] != "app-one-cache" {
		t.Errorf("missing cache name label, got %v", cluster.Labels)
	}
	if cluster.Spec.Shards != 1 {
		t.Errorf("shards: want 1, got %d", cluster.Spec.Shards)
	}
	if cluster.Spec.ReplicasPerShard != 1 {
		t.Errorf("replicas: want 1, got %d", cluster.Spec.ReplicasPerShard)
	}
	if cluster.Spec.Exporter.Enabled == nil || !*cluster.Spec.Exporter.Enabled {
		t.Errorf("exporter: want enabled, got %v", cluster.Spec.Exporter.Enabled)
	}
	if cluster.Spec.Image != "" || cluster.Spec.Exporter.Image != "" {
		t.Errorf("images: want upstream defaults when unset, got %q / %q", cluster.Spec.Image, cluster.Spec.Exporter.Image)
	}
	if want := ProfileFor(cachev1alpha1.CacheSizeSmall).MaxMemory; cluster.Spec.Config["maxmemory"] != want {
		t.Errorf("maxmemory: want %s, got %q", want, cluster.Spec.Config["maxmemory"])
	}
	if got := cluster.Spec.Config["maxmemory-policy"]; got != "noeviction" {
		t.Errorf("maxmemory-policy: want noeviction, got %q", got)
	}
	if cluster.Spec.Persistence != nil {
		t.Errorf("persistence: want nil, got %+v", cluster.Spec.Persistence)
	}

	memory := cluster.Spec.Resources.Limits.Memory()
	if memory == nil || memory.String() != "256Mi" {
		t.Errorf("memory limit: want 256Mi, got %v", memory)
	}
}

func TestBuildValkeyClusterWithoutPersistenceDisablesSnapshots(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{})

	save, ok := cluster.Spec.Config["save"]
	if !ok || save != "" {
		t.Errorf("save: want an empty value to clear the snapshot schedule, got %q (set=%v)", save, ok)
	}
	if got := cluster.Spec.Config["appendonly"]; got != "no" {
		t.Errorf("appendonly: want no, got %q", got)
	}
}

func TestBuildValkeyClusterLargeWithPersistence(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(func(c *cachev1alpha1.Cache) {
		c.Spec.Size = cachev1alpha1.CacheSizeLarge
		c.Spec.Persistence = true
		c.Spec.EvictionPolicy = cachev1alpha1.CacheEvictionAllKeysLRU
	}), Images{})

	if cluster.Spec.ReplicasPerShard != 2 {
		t.Errorf("replicas: want 2, got %d", cluster.Spec.ReplicasPerShard)
	}
	if got := cluster.Spec.Config["maxmemory-policy"]; got != "allkeys-lru" {
		t.Errorf("maxmemory-policy: want allkeys-lru, got %q", got)
	}
	if _, set := cluster.Spec.Config["save"]; set {
		t.Errorf("save: must not be cleared when persistence is on")
	}
	if cluster.Spec.Persistence == nil {
		t.Fatal("persistence: want set, got nil")
	}
	if got := cluster.Spec.Persistence.Size.String(); got != "8Gi" {
		t.Errorf("pvc size: want 8Gi, got %s", got)
	}
	if string(cluster.Spec.Persistence.ReclaimPolicy) != "Delete" {
		t.Errorf("reclaim policy: want Delete, got %s", cluster.Spec.Persistence.ReclaimPolicy)
	}
}

func TestBuildValkeyClusterImages(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{
		Valkey:   "registry.example/docker.io/valkey/valkey:9.0.0",
		Exporter: "registry.example/docker.io/oliver006/redis_exporter:v1.80.0",
	})

	if cluster.Spec.Image != "registry.example/docker.io/valkey/valkey:9.0.0" {
		t.Errorf("valkey image: got %q", cluster.Spec.Image)
	}
	if cluster.Spec.Exporter.Image != "registry.example/docker.io/oliver006/redis_exporter:v1.80.0" {
		t.Errorf("exporter image: got %q", cluster.Spec.Exporter.Image)
	}
}

func TestBuildValkeyClusterMeshesPods(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{})

	if cluster.Spec.PodMetadata == nil {
		t.Fatal("podMetadata: want set, got nil")
	}
	if got := cluster.Spec.PodMetadata.Annotations["linkerd.io/inject"]; got != "enabled" {
		t.Errorf("podMetadata: want linkerd.io/inject=enabled, got %q", got)
	}
}

func TestBuildValkeyClusterDisablesDefaultUser(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{})
	defaultUser := userByName(t, cluster, "default")

	if defaultUser.State != valkeyv1alpha1.ACLUserStateDisabled {
		t.Errorf("default user: want state Disabled, got %q", defaultUser.State)
	}
	if defaultUser.PasswordType() != valkeyv1alpha1.ACLPasswordTypeDisabled {
		t.Errorf("default user: want password type Disabled so no password can authenticate, got %q", defaultUser.PasswordType())
	}
	if !slices.Equal(defaultUser.Commands.Allow, []string{aclAllCommands}) || len(defaultUser.Commands.Deny) != 0 ||
		!slices.Equal(defaultUser.Keys.ReadWrite, []string{"*"}) || !slices.Equal(defaultUser.Channels.Patterns, []string{"*"}) {
		t.Errorf("default user: want ~* &* +@all, got %+v", defaultUser.ACLPermissions)
	}
	if defaultUser.Password.Secret != nil {
		t.Errorf("default user: must not reference a password Secret, got %+v", defaultUser.Password.Secret)
	}
}

func TestBuildValkeyClusterAppUser(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{})
	appUser := userByName(t, cluster, AuthUsername)

	if appUser.State != valkeyv1alpha1.ACLUserStateEnabled {
		t.Errorf("app user: want state Enabled, got %q", appUser.State)
	}
	if appUser.PasswordType() != valkeyv1alpha1.ACLPasswordTypeSecret || appUser.Password.Secret == nil {
		t.Fatalf("app user: want a password Secret, got %+v", appUser.Password)
	}
	if appUser.Password.Secret.Name != "app-one-cache-cache-auth" {
		t.Errorf("app user: want the auth Secret, got %q", appUser.Password.Secret.Name)
	}
	if !slices.Equal(appUser.Password.Secret.Keys, []string{AuthSecretPasswordKey}) {
		t.Errorf("app user: want password key %q, got %v", AuthSecretPasswordKey, appUser.Password.Secret.Keys)
	}

	rotating := newTestCache(func(c *cachev1alpha1.Cache) {
		meta.SetStatusCondition(&c.Status.Conditions, metav1.Condition{
			Type: string(cachev1alpha1.ConditionPasswordRotated), Status: metav1.ConditionFalse, Reason: ReasonPasswordStaged,
		})
	})
	rotatingUser := userByName(t, BuildValkeyCluster(rotating, Images{}), AuthUsername)
	if !slices.Equal(rotatingUser.Password.Secret.Keys, []string{AuthSecretPasswordKey, AuthSecretPreviousPasswordKey, AuthSecretNextPasswordKey}) {
		t.Errorf("app user while a password is staged: want all three keys, got %v", rotatingUser.Password.Secret.Keys)
	}
	if !slices.Equal(appUser.Commands.Allow, []string{aclAllCommands}) {
		t.Errorf("app user: want +@all, got allow %v", appUser.Commands.Allow)
	}
	if !slices.Equal(appUser.Commands.Deny, []string{aclAdminCommands, aclDangerousCommands}) {
		t.Errorf("app user: want -@admin -@dangerous, got deny %v", appUser.Commands.Deny)
	}
	if !slices.Equal(appUser.Keys.ReadWrite, []string{"*"}) {
		t.Errorf("app user: want all keys, got %v", appUser.Keys.ReadWrite)
	}
	if !slices.Equal(appUser.Channels.Patterns, []string{"*"}) {
		t.Errorf("app user: want all channels, got %v", appUser.Channels.Patterns)
	}
}

func TestBuildValkeyClusterSecurityContext(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(nil), Images{})

	pod := cluster.Spec.PodSecurityContext
	if pod == nil || pod.RunAsNonRoot == nil || !*pod.RunAsNonRoot {
		t.Fatalf("pod security context: want runAsNonRoot, got %+v", pod)
	}
	for name, got := range map[string]*int64{"runAsUser": pod.RunAsUser, "runAsGroup": pod.RunAsGroup, "fsGroup": pod.FSGroup} {
		if got == nil || *got != 999 {
			t.Errorf("%s: want 999, got %v", name, got)
		}
	}
	if pod.SeccompProfile == nil || pod.SeccompProfile.Type != "RuntimeDefault" {
		t.Errorf("seccomp: want RuntimeDefault, got %+v", pod.SeccompProfile)
	}

	if len(cluster.Spec.Containers) != 2 {
		t.Fatalf("containers: want patches for server and metrics-exporter, got %d", len(cluster.Spec.Containers))
	}
	for _, container := range cluster.Spec.Containers {
		sc := container.SecurityContext
		if sc == nil || sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
			t.Errorf("%s: want allowPrivilegeEscalation=false", container.Name)
		}
		if sc == nil || sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem {
			t.Errorf("%s: want readOnlyRootFilesystem=true", container.Name)
		}
		if sc == nil || sc.Capabilities == nil || !slices.Contains(sc.Capabilities.Drop, "ALL") {
			t.Errorf("%s: want all capabilities dropped", container.Name)
		}
	}
}

func TestValkeyServiceNameUsesUpstreamPrefix(t *testing.T) {
	t.Parallel()

	if got := ValkeyServiceName(newTestCache(nil)); got != "valkey-app-one-cache" {
		t.Errorf("service name: want valkey-app-one-cache, got %q", got)
	}
}

func TestBuildValkeyClusterEmptyEvictionPolicyFallsBack(t *testing.T) {
	t.Parallel()

	cluster := BuildValkeyCluster(newTestCache(func(c *cachev1alpha1.Cache) {
		c.Spec.EvictionPolicy = ""
	}), Images{})

	if got := cluster.Spec.Config["maxmemory-policy"]; got != "noeviction" {
		t.Errorf("maxmemory-policy: want noeviction, got %q", got)
	}
}

func TestValkeyNamesFitLongestAdmittedCacheName(t *testing.T) {
	t.Parallel()

	longest := newTestCache(func(c *cachev1alpha1.Cache) {
		c.Name = strings.Repeat("a", cachev1alpha1.MaxCacheNameLength)
	})
	serviceName := ValkeyServiceName(longest)
	if errs := validation.IsDNS1035Label(serviceName); len(errs) != 0 {
		t.Errorf("service name %q for the longest admitted Cache name is not a valid Service name: %v", serviceName, errs)
	}

	// The valkey-operator names the StatefulSet of each node
	// valkey-<name>-<shard>-<node>. The controller-revision-hash pod label
	// holds that name, a dash, and a 10-character hash.
	const revisionHashSuffix = 11
	var maxReplicas int32
	for _, profile := range sizeProfiles {
		maxReplicas = max(maxReplicas, profile.Replicas)
	}
	statefulSetName := fmt.Sprintf("%s-0-%d", serviceName, maxReplicas)
	if got := len(statefulSetName) + revisionHashSuffix; got != validation.LabelValueMaxLength {
		t.Errorf("revision hash label length: want %d so the CRD limit is not stricter than needed, got %d", validation.LabelValueMaxLength, got)
	}

	// The ValkeyCluster CRD admits a name when name + digits(shards-1) +
	// digits(replicasPerShard) is at most 43. Every size must pass it with
	// the longest Cache name, or the Cache CRD admits a Cache that the
	// ValkeyCluster CRD rejects.
	const upstreamNameBudget = 43
	for size := range sizeProfiles {
		cluster := BuildValkeyCluster(newTestCache(func(c *cachev1alpha1.Cache) {
			c.Name = longest.Name
			c.Spec.Size = size
		}), Images{})
		got := len(cluster.Name) + len(strconv.Itoa(int(cluster.Spec.Shards-1))) + len(strconv.Itoa(int(cluster.Spec.ReplicasPerShard)))
		if got > upstreamNameBudget {
			t.Errorf("size %s: the ValkeyCluster name rule counts %d, more than %d", size, got, upstreamNameBudget)
		}
	}
}

func TestBuildValkeyClusterCarriesTheRotationTime(t *testing.T) {
	t.Parallel()

	if got := BuildValkeyCluster(newTestCache(nil), Images{}).Annotations; len(got) != 0 {
		t.Errorf("before a rotation: want no annotations, got %v", got)
	}
	rotated := time.Date(2026, 9, 19, 8, 0, 0, 0, time.UTC)
	cache := newTestCache(func(c *cachev1alpha1.Cache) {
		c.Status.PasswordRotation = &cachev1alpha1.PasswordRotationStatus{LastRotatedAt: &metav1.Time{Time: rotated}}
	})
	if got := BuildValkeyCluster(cache, Images{}).Annotations[PasswordRotatedAtAnnotation]; got != "2026-09-19T08:00:00Z" {
		t.Errorf("after a rotation: want the rotation time, got %q", got)
	}

	staged := newTestCache(func(c *cachev1alpha1.Cache) {
		c.Status.PasswordRotation = &cachev1alpha1.PasswordRotationStatus{StagedAt: &metav1.Time{Time: rotated.Add(time.Minute)}}
	})
	annotations := BuildValkeyCluster(staged, Images{}).Annotations
	if annotations[PasswordStagedAtAnnotation] != "2026-09-19T08:01:00Z" || annotations[PasswordRotatedAtAnnotation] != "" {
		t.Errorf("while staged: want the staged time only, got %v", annotations)
	}
}
