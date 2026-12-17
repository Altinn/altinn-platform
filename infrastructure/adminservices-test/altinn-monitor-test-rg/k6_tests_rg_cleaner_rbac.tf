# The cleaner operator from altinn-platform-validation-tests
# (operators/cleaner) deletes finished k6 TestRuns and their ConfigMaps. Its
# Deploy Cleanup Operator workflow applies the operator's kustomize output
# with the same service principal as testudo's deploy. These are the least
# permissions that deploying, redeploying and removing it need, and all of
# them are limited to the cleaner namespace or to the cleaner's own
# cluster-wide objects. The namespace already exists in the cluster and is not
# managed here; the deploy group may read and patch it, never delete it.
locals {
  cleaner_namespace    = "cleaner-system"
  cleaner_deploy_group = var.k8s_rbac["platform"].sp_group

  # The cluster-wide RBAC objects in the operator's kustomize output (with its
  # cleaner- name prefix). The deploy group may only change, delete, escalate
  # or bind these, so it cannot give itself or anyone else other permissions.
  cleaner_cluster_roles = [
    "cleaner-manager-role",
    "cleaner-metrics-auth-role",
    "cleaner-metrics-reader",
  ]
  cleaner_cluster_role_bindings = [
    "cleaner-manager-rolebinding",
    "cleaner-metrics-auth-rolebinding",
    "cleaner-cleaner-prometheus-metrics-reader",
  ]
}

# Cluster-wide objects cannot be put in a namespace, so this is a ClusterRole,
# limited by name to the cleaner namespace and the cleaner's own roles.
resource "kubernetes_cluster_role_v1" "cleaner_deploy" {
  metadata {
    name = "cleaner-deploy"
  }
  rule {
    api_groups     = [""]
    resources      = ["namespaces"]
    resource_names = [local.cleaner_namespace]
    verbs          = ["get", "patch"]
  }
  # Kubernetes cannot limit create to names, so it has a rule of its own.
  rule {
    api_groups = ["rbac.authorization.k8s.io"]
    resources  = ["clusterroles", "clusterrolebindings"]
    verbs      = ["create"]
  }
  rule {
    api_groups     = ["rbac.authorization.k8s.io"]
    resources      = ["clusterroles"]
    resource_names = local.cleaner_cluster_roles
    verbs          = ["get", "patch", "delete", "escalate", "bind"]
  }
  rule {
    api_groups     = ["rbac.authorization.k8s.io"]
    resources      = ["clusterrolebindings"]
    resource_names = local.cleaner_cluster_role_bindings
    verbs          = ["get", "patch", "delete"]
  }
}

resource "kubernetes_cluster_role_binding_v1" "cleaner_deploy" {
  metadata {
    name = "cleaner-deploy"
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "ClusterRole"
    name      = kubernetes_cluster_role_v1.cleaner_deploy.metadata[0].name
  }
  subject {
    kind = "Group"
    name = local.cleaner_deploy_group
  }
}

# Everything else lives in the cleaner namespace.
resource "kubernetes_role_v1" "cleaner_deploy" {
  metadata {
    name      = "cleaner-deploy"
    namespace = local.cleaner_namespace
  }
  rule {
    api_groups = ["apps"]
    resources  = ["deployments"]
    verbs      = ["get", "create", "patch", "delete"]
  }
  rule {
    api_groups = [""]
    resources  = ["services", "serviceaccounts"]
    verbs      = ["get", "create", "patch", "delete"]
  }
  rule {
    api_groups = ["monitoring.coreos.com"]
    resources  = ["servicemonitors"]
    verbs      = ["get", "create", "patch", "delete"]
  }
  rule {
    api_groups = ["rbac.authorization.k8s.io"]
    resources  = ["roles", "rolebindings"]
    verbs      = ["create"]
  }
  rule {
    api_groups     = ["rbac.authorization.k8s.io"]
    resources      = ["roles"]
    resource_names = ["cleaner-leader-election-role"]
    verbs          = ["get", "patch", "delete", "escalate", "bind"]
  }
  rule {
    api_groups     = ["rbac.authorization.k8s.io"]
    resources      = ["rolebindings"]
    resource_names = ["cleaner-leader-election-rolebinding"]
    verbs          = ["get", "patch", "delete"]
  }
}

resource "kubernetes_role_binding_v1" "cleaner_deploy" {
  metadata {
    name      = "cleaner-deploy"
    namespace = local.cleaner_namespace
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "Role"
    name      = kubernetes_role_v1.cleaner_deploy.metadata[0].name
  }
  subject {
    kind = "Group"
    name = local.cleaner_deploy_group
  }
}
