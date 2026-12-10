locals {
  testudo_users_group  = "2c631e81-729b-4417-a004-7c4d3f1d3839"
  testudo_deploy_group = var.k8s_rbac["platform"].sp_group
}

resource "kubernetes_role_v1" "testudo_port_forward" {
  metadata {
    name      = "testudo-port-forward"
    namespace = kubernetes_namespace.testudo.metadata[0].name
  }
  rule {
    api_groups = [""]
    resources  = ["pods", "services"]
    verbs      = ["get", "list", "watch"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods/portforward"]
    verbs      = ["create"]
  }
}

resource "kubernetes_role_binding_v1" "testudo_port_forward" {
  metadata {
    name      = "testudo-port-forward"
    namespace = kubernetes_namespace.testudo.metadata[0].name
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "Role"
    name      = kubernetes_role_v1.testudo_port_forward.metadata[0].name
  }
  subject {
    kind = "Group"
    name = local.testudo_users_group
  }
}

# testudo has no dev-access binding, so its users get the same sealed secrets
# access as dev-access gives the other namespaces' users.
resource "kubernetes_role_v1" "testudo_sealed_secrets" {
  metadata {
    name      = "testudo-sealed-secrets"
    namespace = kubernetes_namespace.testudo.metadata[0].name
  }
  rule {
    api_groups = ["bitnami.com"]
    resources  = ["sealedsecrets"]
    verbs      = ["get", "list", "watch", "create", "update", "patch", "delete"]
  }
}

resource "kubernetes_role_binding_v1" "testudo_sealed_secrets" {
  metadata {
    name      = "testudo-sealed-secrets"
    namespace = kubernetes_namespace.testudo.metadata[0].name
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "Role"
    name      = kubernetes_role_v1.testudo_sealed_secrets.metadata[0].name
  }
  subject {
    kind = "Group"
    name = local.testudo_users_group
  }
}

resource "kubernetes_role_v1" "testudo_deploy" {
  metadata {
    name      = "testudo-deploy"
    namespace = kubernetes_namespace.testudo.metadata[0].name
  }
  rule {
    api_groups = ["apps"]
    resources  = ["deployments"]
    verbs      = ["get", "list", "watch", "create", "update", "patch"]
  }
  rule {
    api_groups = [""]
    resources  = ["services"]
    verbs      = ["get", "list", "create", "update", "patch"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods"]
    verbs      = ["get", "list"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods/log"]
    verbs      = ["get"]
  }
}

resource "kubernetes_role_binding_v1" "testudo_deploy" {
  metadata {
    name      = "testudo-deploy"
    namespace = kubernetes_namespace.testudo.metadata[0].name
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "Role"
    name      = kubernetes_role_v1.testudo_deploy.metadata[0].name
  }
  subject {
    kind = "Group"
    name = local.testudo_deploy_group
  }
}
