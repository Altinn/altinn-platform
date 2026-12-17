package cache

import (
	"slices"
	"testing"
)

func TestBuildMeshPoliciesServers(t *testing.T) {
	t.Parallel()

	policies := BuildMeshPolicies(newTestCache(nil))

	if policies.ClientServer.Name != "app-one-cache-cache-client" || policies.BusServer.Name != "app-one-cache-cache-bus" {
		t.Fatalf("unexpected server names: %s, %s", policies.ClientServer.Name, policies.BusServer.Name)
	}
	if policies.ClientServer.Spec.Port.IntValue() != 6379 || policies.BusServer.Spec.Port.IntValue() != 16379 {
		t.Errorf("ports: want 6379 and 16379, got %v and %v", policies.ClientServer.Spec.Port, policies.BusServer.Spec.Port)
	}
	for _, server := range []string{policies.ClientServer.Spec.ProxyProtocol, policies.BusServer.Spec.ProxyProtocol} {
		if server != "opaque" {
			t.Errorf("proxy protocol: want opaque, got %q", server)
		}
	}
	if got := policies.ClientServer.Spec.PodSelector.MatchLabels[valkeyClusterLabel]; got != "app-one-cache" {
		t.Errorf("pod selector: want the Valkey pods of app-one-cache, got %q", got)
	}
	if policies.ClientServer.Namespace != "team-a" || policies.ClientServer.Labels[ManagedByLabel] != ManagedByValue {
		t.Errorf("namespace/labels: got %s %v", policies.ClientServer.Namespace, policies.ClientServer.Labels)
	}
}

func TestBuildMeshPoliciesAuthentication(t *testing.T) {
	t.Parallel()

	policies := BuildMeshPolicies(newTestCache(nil))

	if policies.Authentication.Name != "app-one-cache-cache-clients" {
		t.Errorf("authentication name: got %q", policies.Authentication.Name)
	}
	want := []string{
		"*.team-a.serviceaccount.identity.linkerd.cluster.local",
		"valkey-operator.valkey-operator-system.serviceaccount.identity.linkerd.cluster.local",
	}
	if !slices.Equal(policies.Authentication.Spec.Identities, want) {
		t.Errorf("identities: want %v, got %v", want, policies.Authentication.Spec.Identities)
	}
}

func TestBuildMeshPoliciesAuthorizations(t *testing.T) {
	t.Parallel()

	policies := BuildMeshPolicies(newTestCache(nil))

	if policies.ClientPolicy.Name != policies.ClientServer.Name || policies.BusPolicy.Name != policies.BusServer.Name {
		t.Errorf("policy names must match their servers: %s/%s, %s/%s",
			policies.ClientPolicy.Name, policies.ClientServer.Name, policies.BusPolicy.Name, policies.BusServer.Name)
	}
	target := policies.BusPolicy.Spec.TargetRef
	if string(target.Group) != "policy.linkerd.io" || string(target.Kind) != "Server" || string(target.Name) != "app-one-cache-cache-bus" {
		t.Errorf("bus target ref: got %+v", target)
	}
	refs := policies.ClientPolicy.Spec.RequiredAuthenticationRefs
	if len(refs) != 1 || string(refs[0].Kind) != "MeshTLSAuthentication" || string(refs[0].Name) != policies.Authentication.Name {
		t.Errorf("required authentication refs: got %+v", refs)
	}
}

func TestBuildMetricsPolicies(t *testing.T) {
	t.Parallel()

	cache := newTestCache(nil)
	metrics := BuildMetricsPolicies(cache, Scraper{Namespace: "observability", ServiceAccount: "collector"})

	if metrics.Server.Name != "app-one-cache-cache-metrics" || metrics.Server.Spec.Port.IntValue() != 9121 {
		t.Errorf("metrics server: want the exporter port 9121, got %s %v", metrics.Server.Name, metrics.Server.Spec.Port)
	}
	if metrics.Server.Spec.ProxyProtocol != "HTTP/1" {
		t.Errorf("metrics server: want HTTP/1, got %q", metrics.Server.Spec.ProxyProtocol)
	}
	if metrics.Server.Spec.PodSelector.MatchLabels["valkey.io/cluster"] != "app-one-cache" {
		t.Errorf("metrics server: want the Valkey pods selected, got %v", metrics.Server.Spec.PodSelector)
	}
	identities := metrics.Authentication.Spec.Identities
	if metrics.Authentication.Name != "app-one-cache-cache-scrapers" || len(identities) != 1 {
		t.Fatalf("scraper authentication: want one identity, got %s %+v", metrics.Authentication.Name, identities)
	}
	if identities[0] != "collector.observability.serviceaccount.identity.linkerd.cluster.local" {
		t.Errorf("scraper authentication: want the collector identity, got %q", identities[0])
	}
	if metrics.Policy.Name != metrics.Server.Name || string(metrics.Policy.Spec.TargetRef.Name) != metrics.Server.Name {
		t.Errorf("metrics policy: want it bound to the metrics server, got %s -> %s", metrics.Policy.Name, metrics.Policy.Spec.TargetRef.Name)
	}
	ref := metrics.Policy.Spec.RequiredAuthenticationRefs
	if len(ref) != 1 || string(ref[0].Kind) != "MeshTLSAuthentication" || string(ref[0].Name) != metrics.Authentication.Name {
		t.Errorf("metrics policy: want the scraper MeshTLSAuthentication required, got %+v", ref)
	}
	for _, obj := range []interface{ GetLabels() map[string]string }{metrics.Server, metrics.Authentication, metrics.Policy} {
		if obj.GetLabels()[CacheNameLabel] != cache.Name {
			t.Errorf("metrics object without the cache label: %v", obj.GetLabels())
		}
	}
}

func TestScraperValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		scraper Scraper
		valid   bool
	}{
		{"names", Scraper{Namespace: "observability", ServiceAccount: "collector"}, true},
		{"wildcard service account", Scraper{Namespace: "observability", ServiceAccount: "*"}, false},
		{"wildcard namespace", Scraper{Namespace: "*", ServiceAccount: "collector"}, false},
		{"dotted namespace", Scraper{Namespace: "observability.svc", ServiceAccount: "collector"}, false},
		{"dotted service account", Scraper{Namespace: "observability", ServiceAccount: "collector.v2"}, true},
		{"empty service account", Scraper{Namespace: "observability", ServiceAccount: ""}, false},
		{"empty namespace", Scraper{Namespace: "", ServiceAccount: "collector"}, false},
		{"upper case", Scraper{Namespace: "Observability", ServiceAccount: "collector"}, false},
	}
	for _, tc := range cases {
		if err := tc.scraper.Validate(); (err == nil) != tc.valid {
			t.Errorf("%s: want valid=%v, got %v", tc.name, tc.valid, err)
		}
	}
}

func TestBuildUnmeshedBusPolicies(t *testing.T) {
	t.Parallel()

	cache := newTestCache(nil)
	policies := BuildUnmeshedBusPolicies(cache, []string{"10.240.0.0/16", "fd10:59f0:8c79:240::/64"})

	networks := make([]string, 0, len(policies.Authentication.Spec.Networks))
	for _, network := range policies.Authentication.Spec.Networks {
		networks = append(networks, network.Cidr)
	}
	if !slices.Equal(networks, []string{"10.240.0.0/16", "fd10:59f0:8c79:240::/64"}) {
		t.Errorf("networks: want the pod networks, got %v", networks)
	}
	if policies.Policy.Name != "app-one-cache-cache-bus-unmeshed" || policies.Policy.Namespace != "team-a" {
		t.Errorf("policy: got %s/%s", policies.Policy.Namespace, policies.Policy.Name)
	}
	target := policies.Policy.Spec.TargetRef
	if target.Kind != "Server" || string(target.Name) != BusServerName(cache) {
		t.Errorf("policy target: want the bus Server, got %s %s", target.Kind, target.Name)
	}
	refs := policies.Policy.Spec.RequiredAuthenticationRefs
	if len(refs) != 1 || refs[0].Kind != "NetworkAuthentication" || string(refs[0].Name) != policies.Authentication.Name {
		t.Errorf("policy authentication: want only %s, got %v", policies.Authentication.Name, refs)
	}
	if policies.Authentication.Labels[ManagedByLabel] != ManagedByValue || policies.Policy.Labels[ManagedByLabel] != ManagedByValue {
		t.Error("both objects must carry the managed-by label")
	}
}

func TestParsePodNetworks(t *testing.T) {
	t.Parallel()

	got, err := ParsePodNetworks(" 10.240.0.0/16 , fd10:59f0:8c79:240::/64")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"10.240.0.0/16", "fd10:59f0:8c79:240::/64"}) {
		t.Errorf("want the trimmed networks, got %v", got)
	}
	for _, list := range []string{"", "10.240.0.0/16,", "10.240.0.0", "10.240.5.1/16", "fd10:59f0:8c79:240::1/64"} {
		if _, err := ParsePodNetworks(list); err == nil {
			t.Errorf("%q: want an error", list)
		}
	}
}
