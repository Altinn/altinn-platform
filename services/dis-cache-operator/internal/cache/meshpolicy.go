package cache

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	policyv1alpha1 "github.com/linkerd/linkerd2/controller/gen/apis/policy/v1alpha1"
	serverv1beta3 "github.com/linkerd/linkerd2/controller/gen/apis/server/v1beta3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
)

const (
	// operatorServiceAccount is the service account the valkey-operator Helm
	// chart creates. Together with OperatorNamespace it forms the operator's
	// mesh identity.
	operatorServiceAccount = "valkey-operator"

	// meshTrustDomain is the linkerd identity trust domain on the DIS clusters
	// (the linkerd default; the clusters set no override).
	meshTrustDomain = "cluster.local"

	linkerdPolicyGroup  = "policy.linkerd.io"
	proxyProtocolOpaque = "opaque"
	proxyProtocolHTTP1  = "HTTP/1"

	// MeshProxyAnnotation is the annotation the linkerd proxy injector puts
	// on every pod it adds the proxy to.
	MeshProxyAnnotation = "linkerd.io/proxy-version"
)

// MeshPolicies are the linkerd objects that let clients reach a cache under
// the clusters' default inbound policy (deny): one Server per Valkey port,
// one authentication with the allowed identities, and one authorization per
// Server that binds the two.
type MeshPolicies struct {
	ClientServer   *serverv1beta3.Server
	BusServer      *serverv1beta3.Server
	Authentication *policyv1alpha1.MeshTLSAuthentication
	ClientPolicy   *policyv1alpha1.AuthorizationPolicy
	BusPolicy      *policyv1alpha1.AuthorizationPolicy
}

// ClientServerName returns the name of the Server for the Valkey client port.
func ClientServerName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-client"
}

// BusServerName returns the name of the Server for the Valkey cluster bus port.
func BusServerName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-bus"
}

// MeshAuthenticationName returns the name of the MeshTLSAuthentication for a Cache.
func MeshAuthenticationName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-clients"
}

// MetricsServerName returns the name of the Server for the metrics exporter port.
func MetricsServerName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-metrics"
}

// ScraperAuthenticationName returns the name of the MeshTLSAuthentication
// that describes the metrics scraper.
func ScraperAuthenticationName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-scrapers"
}

// Scraper is the meshed collector that scrapes the exporter port of every
// Cache. Its service account gives the mesh identity the exporter port
// accepts, and its namespace is the NetworkPolicy peer.
type Scraper struct {
	Namespace      string
	ServiceAccount string
}

// Identity returns the linkerd identity of the scraper.
func (s Scraper) Identity() string {
	return MeshIdentity(s.ServiceAccount, s.Namespace)
}

// Validate checks that the namespace and the service account are Kubernetes
// names. A value such as "*" would pass as a linkerd identity wildcard and
// open the exporter port to every service account in the namespace.
func (s Scraper) Validate() error {
	if errs := validation.IsDNS1123Label(s.Namespace); len(errs) > 0 {
		return fmt.Errorf("scraper namespace %q: %s", s.Namespace, strings.Join(errs, "; "))
	}
	if errs := validation.IsDNS1123Subdomain(s.ServiceAccount); len(errs) > 0 {
		return fmt.Errorf("scraper service account %q: %s", s.ServiceAccount, strings.Join(errs, "; "))
	}

	return nil
}

// MetricsPolicies are the linkerd objects that let the metrics scraper reach
// the exporter port of the Valkey pods: one Server for the port, one
// authentication with the scraper identity, and the authorization that binds
// the two.
type MetricsPolicies struct {
	Server         *serverv1beta3.Server
	Authentication *policyv1alpha1.MeshTLSAuthentication
	Policy         *policyv1alpha1.AuthorizationPolicy
}

// BuildMetricsPolicies maps a Cache and the scraper to the linkerd objects
// for the exporter port. The port speaks HTTP/1. The proxy reads the request,
// and linkerd lets the kubelet probes through on its own as long as no
// HTTPRoute binds to this Server. An opaque Server would stop the probes.
func BuildMetricsPolicies(cache *cachev1alpha1.Cache, scraper Scraper) MetricsPolicies {
	server := buildServer(cache, MetricsServerName(cache), valkeyMetricsPort, proxyProtocolHTTP1)

	authentication := &policyv1alpha1.MeshTLSAuthentication{
		ObjectMeta: metav1.ObjectMeta{
			Name:      ScraperAuthenticationName(cache),
			Namespace: cache.Namespace,
			Labels:    Labels(cache),
		},
		Spec: policyv1alpha1.MeshTLSAuthenticationSpec{
			Identities: []string{scraper.Identity()},
		},
	}

	return MetricsPolicies{
		Server:         server,
		Authentication: authentication,
		Policy:         buildAuthorizationPolicy(cache, server, "MeshTLSAuthentication", authentication.Name),
	}
}

// MeshIdentity returns the linkerd identity of a service account.
func MeshIdentity(serviceAccount, namespace string) string {
	return serviceAccount + "." + namespace + ".serviceaccount.identity.linkerd." + meshTrustDomain
}

// BuildMeshPolicies maps a Cache to its linkerd policies. Allowed clients are
// every service account in the cache's namespace and the valkey-operator.
// Both Valkey ports are opaque TCP: the proxy must not try to detect a
// protocol on them.
func BuildMeshPolicies(cache *cachev1alpha1.Cache) MeshPolicies {
	clientServer := buildServer(cache, ClientServerName(cache), valkeyClientPort, proxyProtocolOpaque)
	busServer := buildServer(cache, BusServerName(cache), valkeyClusterBusPort, proxyProtocolOpaque)

	authentication := &policyv1alpha1.MeshTLSAuthentication{
		ObjectMeta: metav1.ObjectMeta{
			Name:      MeshAuthenticationName(cache),
			Namespace: cache.Namespace,
			Labels:    Labels(cache),
		},
		Spec: policyv1alpha1.MeshTLSAuthenticationSpec{
			Identities: []string{
				MeshIdentity("*", cache.Namespace),
				MeshIdentity(operatorServiceAccount, OperatorNamespace),
			},
		},
	}

	return MeshPolicies{
		ClientServer:   clientServer,
		BusServer:      busServer,
		Authentication: authentication,
		ClientPolicy:   buildAuthorizationPolicy(cache, clientServer, "MeshTLSAuthentication", authentication.Name),
		BusPolicy:      buildAuthorizationPolicy(cache, busServer, "MeshTLSAuthentication", authentication.Name),
	}
}

// UnmeshedBusPolicyName returns the name of the AuthorizationPolicy that lets
// Valkey pods without a proxy reach the cluster bus port.
func UnmeshedBusPolicyName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-bus-unmeshed"
}

// PodNetworkAuthenticationName returns the name of the NetworkAuthentication
// that lists the pod IPs of the Valkey pods without a proxy.
func PodNetworkAuthenticationName(cache *cachev1alpha1.Cache) string {
	return cache.Name + "-cache-pod-network"
}

// UnmeshedBusPolicies are the linkerd objects that let a Valkey pod without a
// proxy reach the cluster bus port of a meshed one.
type UnmeshedBusPolicies struct {
	Authentication *policyv1alpha1.NetworkAuthentication
	Policy         *policyv1alpha1.AuthorizationPolicy
}

// BuildUnmeshedBusPolicies maps a Cache and the pod IPs of its Valkey pods
// without a proxy to the linkerd objects that admit unauthenticated
// connections from exactly those addresses to the cluster bus port. A pod
// without a proxy has no mesh identity, so the bus authentication cannot name
// it. Its connections go to port 16379 of a meshed peer directly, where the
// NetworkPolicy admits only the Valkey pods of the same cluster. A meshed
// client arrives on the proxy port 4143 instead, which the NetworkPolicy also
// admits from the scraper namespace. This exception does not admit such a
// client, because its pod IP is not on the list.
func BuildUnmeshedBusPolicies(cache *cachev1alpha1.Cache, podIPs []string) UnmeshedBusPolicies {
	var hosts []string
	for _, ip := range podIPs {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			continue
		}
		hosts = append(hosts, netip.PrefixFrom(addr, addr.BitLen()).String())
	}
	slices.Sort(hosts)
	hosts = slices.Compact(hosts)

	networks := make([]*policyv1alpha1.Network, 0, len(hosts))
	for _, cidr := range hosts {
		networks = append(networks, &policyv1alpha1.Network{Cidr: cidr})
	}
	authentication := &policyv1alpha1.NetworkAuthentication{
		ObjectMeta: metav1.ObjectMeta{
			Name:      PodNetworkAuthenticationName(cache),
			Namespace: cache.Namespace,
			Labels:    Labels(cache),
		},
		Spec: policyv1alpha1.NetworkAuthenticationSpec{Networks: networks},
	}
	policy := buildAuthorizationPolicy(cache, &serverv1beta3.Server{ObjectMeta: metav1.ObjectMeta{Name: BusServerName(cache)}},
		"NetworkAuthentication", authentication.Name)
	policy.Name = UnmeshedBusPolicyName(cache)

	return UnmeshedBusPolicies{Authentication: authentication, Policy: policy}
}

func buildServer(cache *cachev1alpha1.Cache, name string, port int32, protocol string) *serverv1beta3.Server {
	return &serverv1beta3.Server{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: cache.Namespace,
			Labels:    Labels(cache),
		},
		Spec: serverv1beta3.ServerSpec{
			PodSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{valkeyClusterLabel: ValkeyClusterName(cache)},
			},
			Port:          intstr.FromInt32(port),
			ProxyProtocol: protocol,
		},
	}
}

// buildAuthorizationPolicy binds a Server to one authentication, named by
// its kind and name.
func buildAuthorizationPolicy(
	cache *cachev1alpha1.Cache,
	server *serverv1beta3.Server,
	authenticationKind, authenticationName string,
) *policyv1alpha1.AuthorizationPolicy {
	return &policyv1alpha1.AuthorizationPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      server.Name,
			Namespace: cache.Namespace,
			Labels:    Labels(cache),
		},
		Spec: policyv1alpha1.AuthorizationPolicySpec{
			TargetRef: policyTargetRef("Server", server.Name),
			RequiredAuthenticationRefs: []gatewayv1alpha2.PolicyTargetReference{
				policyTargetRef(authenticationKind, authenticationName),
			},
		},
	}
}

func policyTargetRef(kind, name string) gatewayv1alpha2.PolicyTargetReference {
	return gatewayv1alpha2.PolicyTargetReference{
		Group: linkerdPolicyGroup,
		Kind:  gatewayv1alpha2.Kind(kind),
		Name:  gatewayv1alpha2.ObjectName(name),
	}
}
