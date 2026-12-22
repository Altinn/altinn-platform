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

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"os"
	"strings"
	"time"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	authorizationv1 "github.com/Azure/azure-service-operator/v2/api/authorization/v1api20220401"
	dataprotectionv1 "github.com/Azure/azure-service-operator/v2/api/dataprotection/v1api20231101"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	networkv1 "github.com/Azure/azure-service-operator/v2/api/network/v1api20240601"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	"github.com/Altinn/altinn-platform/services/dis-common/platformtags"
	identityv1alpha1 "github.com/Altinn/altinn-platform/services/dis-identity-operator/api/v1alpha1"
	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/config"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/controller"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/database"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/network"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/test/azfakes"
	// +kubebuilder:scaffold:imports
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

// Leader election timings.
// The controller-runtime defaults are 15 s, 10 s and 2 s.
// With the defaults, the operator stops when it cannot renew the lease within 10 s.
// These longer values let the operator continue when the API server is slow.
// Safety rule: lease duration >= 1.5 x renew deadline + retry period.
// With this rule, a leader stops before another instance can take the lease.
// After a restart, the new pod waits 90 s to about 112 s before it takes the lease.
// No instance reconciles in that time.
const (
	// leaderElectionLeaseDuration is the time that another instance waits before it takes the lease.
	leaderElectionLeaseDuration = 90 * time.Second
	// leaderElectionRenewDeadline is the time that the leader tries to renew the lease before it stops.
	leaderElectionRenewDeadline = 45 * time.Second
	// leaderElectionRetryPeriod is the time between two tries to renew the lease.
	// An instance that waits for the lease adds a random delay to this time.
	leaderElectionRetryPeriod = 10 * time.Second
	// serviceAccountNamespaceFile holds the namespace of the pod of the operator.
	serviceAccountNamespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	utilruntime.Must(storagev1alpha1.AddToScheme(scheme))

	utilruntime.Must(identityv1alpha1.AddToScheme(scheme))

	utilruntime.Must(networkv1.AddToScheme(scheme))

	utilruntime.Must(dbforpostgresqlv1.AddToScheme(scheme))

	utilruntime.Must(authorizationv1.AddToScheme(scheme))

	utilruntime.Must(dataprotectionv1.AddToScheme(scheme))

	// +kubebuilder:scaffold:scheme
}

// nolint:gocyclo
func main() {
	var metricsAddr string
	var metricsCertPath, metricsCertName, metricsCertKey string
	var webhookCertPath, webhookCertName, webhookCertKey string
	var webhookPort int
	var enableLeaderElection bool
	var probeAddr string
	var secureMetrics bool
	var enableHTTP2 bool
	var tlsOpts []func(*tls.Config)
	var cred azcore.TokenCredential
	var armOpts *arm.ClientOptions
	var useFakes bool
	var subscriptionID string
	var resourceGroup string
	var vnetName string
	var aksVnetName string
	var aksResourceGroup string
	var tenantID string
	var userProvisionImage string
	var clusterID string
	var rawBaseTags string
	var backupPolicyID string
	var operatorNamespace string
	var provisionUser bool
	flag.StringVar(&metricsAddr, "metrics-bind-address", "0", "The address the metrics endpoint binds to. "+
		"Use :8443 for HTTPS or :8080 for HTTP, or leave as 0 to disable the metrics service.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.BoolVar(&secureMetrics, "metrics-secure", true,
		"If set, the metrics endpoint is served securely via HTTPS. Use --metrics-secure=false to use HTTP instead.")
	flag.StringVar(&webhookCertPath, "webhook-cert-path", "", "The directory that contains the webhook certificate.")
	flag.StringVar(&webhookCertName, "webhook-cert-name", "tls.crt", "The name of the webhook certificate file.")
	flag.StringVar(&webhookCertKey, "webhook-cert-key", "tls.key", "The name of the webhook key file.")
	flag.IntVar(&webhookPort, "webhook-port", 9443, "Port the webhook server listens on. "+
		"Defaults to 9443. Set -1 to disable the webhook server.")
	flag.StringVar(&metricsCertPath, "metrics-cert-path", "",
		"The directory that contains the metrics server certificate.")
	flag.StringVar(&metricsCertName, "metrics-cert-name", "tls.crt", "The name of the metrics server certificate file.")
	flag.StringVar(&metricsCertKey, "metrics-cert-key", "tls.key", "The name of the metrics server key file.")
	flag.BoolVar(&enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics and webhook servers")
	flag.BoolVar(&useFakes, "use-az-fakes", false, "use Azure SDK fake servers (for local/kind)")
	flag.BoolVar(&provisionUser, "provision-user", false, "run user provisioning job and exit")
	flag.StringVar(
		&subscriptionID,
		"subscription-id",
		os.Getenv("DISPG_AZURE_SUBSCRIPTION_ID"),
		"Azure subscription ID (required)",
	)
	flag.StringVar(
		&resourceGroup,
		"resource-group",
		os.Getenv("DISPG_DB_RESOURCE_GROUP"),
		"Azure Resource Group where the DBs are located (required)",
	)
	flag.StringVar(
		&vnetName,
		"vnet-name",
		os.Getenv("DISPG_DB_VNET_NAME"),
		"Azure VNet name (required)",
	)
	flag.StringVar(
		&aksVnetName,
		"aks-vnet",
		os.Getenv("DISPG_AKS_VNET_NAME"),
		"Azure VNet name where the AKS cluster is located (required)",
	)
	flag.StringVar(
		&tenantID,
		"tenant-id",
		os.Getenv("DISPG_AZURE_TENANT_ID"),
		"Azure Tenant ID (required)",
	)
	flag.StringVar(
		&aksResourceGroup,
		"aks-resource-group",
		os.Getenv("DISPG_AKS_RESOURCE_GROUP"),
		"Azure RG for AKS VNet (required)",
	)
	flag.StringVar(
		&userProvisionImage,
		"user-provision-image",
		os.Getenv("DISPG_USER_PROVISION_IMAGE"),
		"Image used for user provisioning Jobs (required)",
	)
	flag.StringVar(
		&clusterID,
		"cluster-id",
		os.Getenv("DISPG_CLUSTER_ID"),
		"Stable, human-readable cluster identifier (e.g. 'admin-test'); appended to new "+
			"Flexible Server AzureNames to keep them globally unique across clusters and "+
			"derivable by out-of-cluster consumers (required)",
	)
	flag.StringVar(
		&rawBaseTags,
		"base-tags",
		os.Getenv("DISPG_BASE_TAGS"),
		"JSON object of platform base tags applied to every Azure resource this operator creates (optional)",
	)
	flag.StringVar(
		&backupPolicyID,
		"backup-policy-id",
		os.Getenv("DISPG_BACKUP_POLICY_ID"),
		"ARM ID of the Azure Backup policy for the long-term backup of prod servers; "+
			"empty turns the long-term backup off (optional)",
	)

	flag.StringVar(
		&operatorNamespace,
		"operator-namespace",
		"",
		"Namespace of the operator, which holds the records of the retained Azure servers; "+
			"empty uses the namespace of the service account of the pod",
	)

	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	if provisionUser {
		if err := database.RunUserProvisioner(context.Background()); err != nil {
			setupLog.Error(err, "user provisioner failed")
			os.Exit(1)
		}
		setupLog.Info("user provisioner completed")
		return
	}

	// if the enable-http2 flag is false (the default), http/2 should be disabled
	// due to its vulnerabilities. More specifically, disabling http/2 will
	// prevent from being vulnerable to the HTTP/2 Stream Cancellation and
	// Rapid Reset CVEs. For more information see:
	// - https://github.com/advisories/GHSA-qppj-fm5r-hxr3
	// - https://github.com/advisories/GHSA-4374-p667-p6c8
	disableHTTP2 := func(c *tls.Config) {
		setupLog.Info("Disabling HTTP/2")
		c.NextProtos = []string{"http/1.1"}
	}

	if !enableHTTP2 {
		tlsOpts = append(tlsOpts, disableHTTP2)
	}

	// Initial webhook TLS options
	webhookTLSOpts := tlsOpts
	webhookServerOptions := webhook.Options{
		TLSOpts: webhookTLSOpts,
		Port:    webhookPort,
	}

	if len(webhookCertPath) > 0 {
		setupLog.Info("Initializing webhook certificate watcher using provided certificates",
			"webhook-cert-path", webhookCertPath, "webhook-cert-name", webhookCertName, "webhook-cert-key", webhookCertKey)

		webhookServerOptions.CertDir = webhookCertPath
		webhookServerOptions.CertName = webhookCertName
		webhookServerOptions.KeyName = webhookCertKey
	}

	webhookServer := webhook.NewServer(webhookServerOptions)

	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'. The Metrics options configure the server.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.25.0/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	metricsServerOptions := metricsserver.Options{
		BindAddress:   metricsAddr,
		SecureServing: secureMetrics,
		TLSOpts:       tlsOpts,
	}

	if secureMetrics {
		// FilterProvider is used to protect the metrics endpoint with authn/authz.
		// These configurations ensure that only authorized users and service accounts
		// can access the metrics endpoint. The RBAC are configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.25.0/pkg/metrics/filters#WithAuthenticationAndAuthorization
		metricsServerOptions.FilterProvider = filters.WithAuthenticationAndAuthorization
	}

	// If the certificate is not specified, controller-runtime will automatically
	// generate self-signed certificates for the metrics server. While convenient for development and testing,
	// this setup is not recommended for production.
	//
	// TODO(user): If you enable certManager, uncomment the following lines:
	// - [METRICS-WITH-CERTS] at config/default/kustomization.yaml to generate and use certificates
	// managed by cert-manager for the metrics server.
	// - [PROMETHEUS-WITH-CERTS] at config/prometheus/kustomization.yaml for TLS certification.
	if len(metricsCertPath) > 0 {
		setupLog.Info("Initializing metrics certificate watcher using provided certificates",
			"metrics-cert-path", metricsCertPath, "metrics-cert-name", metricsCertName, "metrics-cert-key", metricsCertKey)

		metricsServerOptions.CertDir = metricsCertPath
		metricsServerOptions.CertName = metricsCertName
		metricsServerOptions.KeyName = metricsCertKey
	}

	// The manager options take pointers, so the constants need local copies.
	leaseDuration := leaderElectionLeaseDuration
	renewDeadline := leaderElectionRenewDeadline
	retryPeriod := leaderElectionRetryPeriod

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsServerOptions,
		WebhookServer:          webhookServer,
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "12faf103.dis.altinn.cloud",
		LeaseDuration:          &leaseDuration,
		RenewDeadline:          &renewDeadline,
		RetryPeriod:            &retryPeriod,
		// LeaderElectionReleaseOnCancel stays off.
		// With this option, a leader that fails to renew the lease first tries to release it.
		// The controllers stop only after that try ends.
		// The try can take up to the renew deadline when the API server is slow.
		// In that time the lease can expire, and a second instance can become the leader.
		// Two active instances can give one subnet to two servers.
		// The cost of leaving the option off: after each restart, the new pod waits
		// at least the lease duration before it takes the lease.
		// No instance reconciles in that time.
	})
	if err != nil {
		setupLog.Error(err, "Failed to start manager")
		os.Exit(1)
	}

	if useFakes {
		// Fake set of subnets that Terraform would have created.
		srv := azfakes.SubnetsServerOneVNet([]string{
			"10.100.1.0/28",
			"10.100.1.16/28",
			"10.100.1.32/28",
		})
		// Fake DBs VNet. The operator creates servers in the region of this VNet.
		vnetSrv := azfakes.VirtualNetworksServerWithLocation("norwayeast")
		env := azfakes.NewNetworkEnv(srv, vnetSrv)
		cred = env.Cred
		armOpts = env.ARM
		setupLog.Info("running with Azure SDK fakes for armnetwork")
	} else {
		cred, err = azidentity.NewDefaultAzureCredential(nil)
		if err != nil {
			setupLog.Error(err, "azure credential error")
			os.Exit(1)
		}
		armOpts = nil
	}

	opCfg, err := config.NewOperatorConfig(
		resourceGroup,
		vnetName,
		aksVnetName,
		subscriptionID,
		tenantID,
		aksResourceGroup,
		userProvisionImage,
		clusterID,
		useFakes,
	)
	if err != nil {
		setupLog.Error(err, "invalid operator configuration")
		os.Exit(1)
	}

	baseTags, err := platformtags.ParseBase(rawBaseTags)
	if err != nil {
		setupLog.Error(err, "ignoring invalid base-tags value; Azure resources will not receive platform tags")
	}
	opCfg.BaseTags = baseTags

	// The long-term backup is optional. A value that is not a backup policy ID
	// stops the operator: a wrong value must not turn the backup off silently.
	if backupPolicyID = strings.TrimSpace(backupPolicyID); backupPolicyID != "" {
		backupVaultID, err := database.BackupVaultIDFromPolicyID(backupPolicyID)
		if err != nil {
			setupLog.Error(err, "invalid backup-policy-id")
			os.Exit(1)
		}
		opCfg.BackupPolicyID = backupPolicyID
		opCfg.BackupVaultID = backupVaultID
		setupLog.Info("long-term backup is on for prod servers", "backupPolicyID", backupPolicyID)
	}

	// Startup context just for fetching the subnet catalog and the VNet location
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	subnetCatalog, err := network.FetchSubnetCatalog(ctx, opCfg, cred, armOpts)
	if err != nil {
		if errors.Is(err, network.ErrEmptyCatalog) {
			setupLog.Error(err, "subnet catalog is empty; check VNet/subnet config for PostgreSQL")
		} else {
			setupLog.Error(err, "failed to fetch subnets from Azure")
		}
		os.Exit(1)
	}

	// The operator creates every FlexibleServer in the region of the DBs VNet.
	location, err := network.FetchVNetLocation(ctx, opCfg, cred, armOpts)
	if err != nil {
		if errors.Is(err, network.ErrEmptyVNetLocation) {
			setupLog.Error(err, "DBs VNet has no location; check VNet config for PostgreSQL")
		} else {
			setupLog.Error(err, "failed to fetch the DBs VNet from Azure")
		}
		os.Exit(1)
	}
	opCfg.Location = location
	setupLog.Info("using the region of the DBs VNet for new servers", "location", location)

	if operatorNamespace == "" {
		namespace, err := os.ReadFile(serviceAccountNamespaceFile)
		if operatorNamespace = strings.TrimSpace(string(namespace)); operatorNamespace == "" {
			setupLog.Error(err, "Failed to read the namespace of the operator; set --operator-namespace")
			os.Exit(1)
		}
	}

	if err := (&controller.DatabaseServerReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		APIReader:         mgr.GetAPIReader(),
		SubnetCatalog:     subnetCatalog,
		Config:            *opCfg,
		OperatorNamespace: operatorNamespace,
		Recorder:          mgr.GetEventRecorder("dis-pgsql-operator"),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "databaseserver")
		os.Exit(1)
	}
	if err := (&controller.DatabaseReconciler{
		Client:    mgr.GetClient(),
		Scheme:    mgr.GetScheme(),
		APIReader: mgr.GetAPIReader(),
		Config:    *opCfg,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "database")
		os.Exit(1)
	}
	// +kubebuilder:scaffold:builder

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("Starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "Failed to run manager")
		os.Exit(1)
	}
}
