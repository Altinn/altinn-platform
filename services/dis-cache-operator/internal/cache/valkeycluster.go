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

// Package cache maps Cache resources to the objects the operator manages.
package cache

import (
	"time"

	valkeyv1alpha1 "github.com/valkey-io/valkey-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
)

const (
	// ManagedByLabel marks objects this operator manages.
	ManagedByLabel = "cache.dis.altinn.cloud/managed-by"
	// ManagedByValue is the value of ManagedByLabel.
	ManagedByValue = "dis-cache-operator"
	// CacheNameLabel carries the name of the owning Cache resource.
	CacheNameLabel = "cache.dis.altinn.cloud/cache"

	// Valkey configuration parameters.
	maxMemoryKey       = "maxmemory"
	maxMemoryPolicyKey = "maxmemory-policy"
	saveKey            = "save"
	appendOnlyKey      = "appendonly"

	// valkeyUID is the uid and gid of the valkey user in the official image.
	// The image entrypoint would switch to it, but the valkey-operator starts
	// valkey-server directly, so the pod must set the user itself.
	valkeyUID int64 = 999

	// Container names the valkey-operator uses in the Valkey pods.
	serverContainerName   = "server"
	exporterContainerName = "metrics-exporter"

	// valkeyServicePrefix is the prefix the valkey-operator puts on the
	// headless Service of a ValkeyCluster.
	valkeyServicePrefix = "valkey-"

	// linkerdInjectAnnotation on the Valkey pods adds the linkerd proxy. The
	// operator configures Valkey without TLS, so the mesh encrypts the traffic.
	linkerdInjectAnnotation = "linkerd.io/inject"
	linkerdInjectEnabled    = "enabled"

	// Valkey ACL command categories.
	aclAllCommands       = "@all"
	aclAdminCommands     = "@admin"
	aclDangerousCommands = "@dangerous"
)

// Images names the container images the operator sets on a ValkeyCluster.
// The platform points them at the ACR pull-through cache. An empty value
// keeps the upstream default, which pulls from Docker Hub.
type Images struct {
	Valkey   string
	Exporter string
}

// ValkeyClusterName returns the name of the ValkeyCluster for a Cache.
// Kubernetes names are unique per namespace, so the Cache name is enough.
func ValkeyClusterName(cache *cachev1alpha1.Cache) string {
	return cache.Name
}

// ValkeyServiceName returns the name of the Valkey Service for a Cache.
func ValkeyServiceName(cache *cachev1alpha1.Cache) string {
	return valkeyServicePrefix + ValkeyClusterName(cache)
}

// Labels returns the labels for objects the operator creates for a Cache.
func Labels(cache *cachev1alpha1.Cache) map[string]string {
	return map[string]string{
		ManagedByLabel: ManagedByValue,
		CacheNameLabel: cache.Name,
	}
}

// BuildValkeyCluster maps a Cache to the ValkeyCluster the valkey-operator
// runs. The owner reference is set by the controller.
func BuildValkeyCluster(cache *cachev1alpha1.Cache, images Images) *valkeyv1alpha1.ValkeyCluster {
	profile := ProfileFor(cache.Spec.Size)

	config := map[string]string{
		maxMemoryKey:       profile.MaxMemory,
		maxMemoryPolicyKey: evictionPolicy(cache),
	}
	if !cache.Spec.Persistence {
		// Valkey keeps a built-in snapshot schedule unless save is cleared.
		// Without this, a cache without persistence still writes its data
		// to the node disk.
		config[saveKey] = ""
		config[appendOnlyKey] = "no"
	}

	cluster := &valkeyv1alpha1.ValkeyCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:        ValkeyClusterName(cache),
			Namespace:   cache.Namespace,
			Labels:      Labels(cache),
			Annotations: rotationAnnotations(cache),
		},
		Spec: valkeyv1alpha1.ValkeyClusterSpec{
			Image:              images.Valkey,
			Shards:             1,
			ReplicasPerShard:   profile.Replicas,
			Resources:          profile.Resources(),
			Config:             config,
			ACL:                &valkeyv1alpha1.ACLSpec{Users: valkeyUsers(cache)},
			Exporter:           valkeyv1alpha1.ExporterSpec{Image: images.Exporter, Enabled: ptr.To(true)},
			PodSecurityContext: podSecurityContext(),
			Containers:         hardenedContainers(),
			PodMetadata: &valkeyv1alpha1.EmbeddedObjectMetadata{
				Annotations: map[string]string{linkerdInjectAnnotation: linkerdInjectEnabled},
			},
		},
	}

	if cache.Spec.Persistence {
		cluster.Spec.Persistence = &valkeyv1alpha1.PersistenceSpec{
			Size: profile.PVCSize,
			// Cache data is disposable: remove the volume with the node.
			ReclaimPolicy: valkeyv1alpha1.PersistenceReclaimPolicyDelete,
		}
	}

	return cluster
}

// valkeyUsers returns the ACL users for a Cache: the disabled built-in default
// user and the app user. The valkey-operator disables an undeclared default
// user too, but the API server moves a ValkeyCluster from spec.users to
// spec.acl.users only when acl.users keeps every user name, and spec.users
// lists default.
//
// A disabled user cannot log in, whatever its permissions. The default user
// keeps ~* &* +@all because Valkey checks its permissions when it loads the
// AOF (valkey-io/valkey#3983) and on slot migration (valkey-io/valkey#2783).
func valkeyUsers(cache *cachev1alpha1.Cache) []valkeyv1alpha1.ACLUserSpec {
	return []valkeyv1alpha1.ACLUserSpec{
		{
			Name:     "default",
			State:    valkeyv1alpha1.ACLUserStateDisabled,
			Password: &valkeyv1alpha1.ACLUserPassword{Type: valkeyv1alpha1.ACLPasswordTypeDisabled},
			ACLPermissions: valkeyv1alpha1.ACLPermissions{
				Commands: valkeyv1alpha1.CommandsAclSpec{Allow: []string{aclAllCommands}},
				Keys:     valkeyv1alpha1.KeysAclSpec{ReadWrite: []string{"*"}},
				Channels: valkeyv1alpha1.ChannelsAclSpec{Patterns: []string{"*"}},
			},
		},
		{
			Name:  AuthUsername,
			State: valkeyv1alpha1.ACLUserStateEnabled,
			Password: &valkeyv1alpha1.ACLUserPassword{
				Type: valkeyv1alpha1.ACLPasswordTypeSecret,
				Secret: &valkeyv1alpha1.PasswordSecretSpec{
					Name: AuthSecretName(cache),
					Keys: PasswordKeys(cache),
				},
			},
			ACLPermissions: valkeyv1alpha1.ACLPermissions{
				Commands: valkeyv1alpha1.CommandsAclSpec{
					Allow: []string{aclAllCommands},
					Deny:  []string{aclAdminCommands, aclDangerousCommands},
				},
				Keys:     valkeyv1alpha1.KeysAclSpec{ReadWrite: []string{"*"}},
				Channels: valkeyv1alpha1.ChannelsAclSpec{Patterns: []string{"*"}},
			},
		},
	}
}

func podSecurityContext() *corev1.PodSecurityContext {
	return &corev1.PodSecurityContext{
		RunAsNonRoot:   ptr.To(true),
		RunAsUser:      ptr.To(valkeyUID),
		RunAsGroup:     ptr.To(valkeyUID),
		FSGroup:        ptr.To(valkeyUID),
		SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}
}

// hardenedContainers returns strategic-merge patches for the containers the
// valkey-operator creates. Valkey writes only to /data, which is a volume.
func hardenedContainers() []corev1.Container {
	securityContext := func() *corev1.SecurityContext {
		return &corev1.SecurityContext{
			AllowPrivilegeEscalation: ptr.To(false),
			ReadOnlyRootFilesystem:   ptr.To(true),
			Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		}
	}

	return []corev1.Container{
		{Name: serverContainerName, SecurityContext: securityContext()},
		{Name: exporterContainerName, SecurityContext: securityContext()},
	}
}

// evictionPolicy returns the maxmemory-policy value for a Cache. An empty
// value returns noeviction: the CRD defaults spec.evictionPolicy, so an empty
// value only appears on objects that did not pass the API server.
func evictionPolicy(cache *cachev1alpha1.Cache) string {
	if cache.Spec.EvictionPolicy == "" {
		return string(cachev1alpha1.CacheEvictionNoEviction)
	}

	return string(cache.Spec.EvictionPolicy)
}

// PasswordRotatedAtAnnotation carries the time of the last password rotation
// on the ValkeyCluster. The valkey-operator reads the auth Secret on its own
// timer only; a change of this annotation gives it an event, so it loads both
// passwords right after a rotation.
const PasswordRotatedAtAnnotation = "cache.dis.altinn.cloud/password-rotated-at"

// ValkeyClusterLabel is the label the valkey-operator puts on every object
// of a ValkeyCluster, with the cluster name as the value.
const ValkeyClusterLabel = "valkey.io/cluster"

// PasswordStagedAtAnnotation carries the time the new password was staged.
// A change of this annotation gives the valkey-operator an event, so it loads
// the staged password right away and the wait for the nodes stays short.
const PasswordStagedAtAnnotation = "cache.dis.altinn.cloud/password-staged-at"

// rotationAnnotations returns the ValkeyCluster annotations for a Cache: the
// rotation time when a rotation happened, the staged time while a password
// is staged, nothing before that.
func rotationAnnotations(cache *cachev1alpha1.Cache) map[string]string {
	status := cache.Status.PasswordRotation
	if status == nil {
		return nil
	}
	annotations := map[string]string{}
	if status.LastRotatedAt != nil {
		annotations[PasswordRotatedAtAnnotation] = status.LastRotatedAt.UTC().Format(time.RFC3339)
	}
	if status.StagedAt != nil {
		annotations[PasswordStagedAtAnnotation] = status.StagedAt.UTC().Format(time.RFC3339)
	}
	if len(annotations) == 0 {
		return nil
	}

	return annotations
}
