resource "azurerm_role_assignment" "azure_kubernetes_service_cluster_user_role" {
  scope                = azurerm_kubernetes_cluster.k6tests.id
  role_definition_name = "Azure Kubernetes Service Cluster User Role"
  principal_id         = "b95b1fc9-7f21-49c3-8932-07161cd9ac5a"
}

resource "azurerm_role_assignment" "reader_user_role" {
  scope                = azurerm_log_analytics_workspace.k6tests.id
  role_definition_name = "Reader"
  principal_id         = "b95b1fc9-7f21-49c3-8932-07161cd9ac5a"
}

resource "kubernetes_service_account_v1" "k6" {
  for_each = var.k8s_rbac
  metadata {
    name      = "k6"
    namespace = each.value.namespace
  }
}

resource "kubernetes_role_v1" "k6_tests_manager" {
  for_each = var.k8s_rbac
  metadata {
    name      = "k6"
    namespace = each.value.namespace
  }
  rule {
    api_groups = ["k6.io"]
    resources  = ["testruns"]
    verbs      = ["get", "list", "watch", "create", "update", "patch", "delete"]
  }
  rule {
    api_groups = [""]
    resources  = ["configmaps"]
    verbs      = ["get", "list", "watch", "delete", "patch", "create"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods"]
    verbs      = ["get", "list", "watch"]
  }
  # testudo k6 apply --follow prints the logs of the runner pods.
  rule {
    api_groups = [""]
    resources  = ["pods/log"]
    verbs      = ["get"]
  }

}

resource "kubernetes_role_binding_v1" "k6_tests_manager" {
  for_each = var.k8s_rbac

  metadata {
    name      = "k6"
    namespace = each.value.namespace
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "Role"
    name      = "k6"
  }
  subject {
    kind      = "ServiceAccount"
    namespace = each.value.namespace
    name      = "k6"
  }
}

resource "kubernetes_cluster_role_v1" "dev_access" {
  metadata {
    name = "dev-access"
  }

  rule {
    api_groups = [""]
    resources  = ["configmaps"]
    verbs      = ["get", "list", "watch", "delete", "patch"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods"]
    verbs      = ["get", "list", "watch"]
  }
  rule {
    api_groups = ["k6.io"]
    resources  = ["testruns"]
    verbs      = ["get", "list", "watch", "create", "update", "patch", "delete"]
  }
  /*
  rule {
    api_groups = [""]
    resources  = ["secrets"]
    verbs      = ["list", "watch"]
  }
  */
  rule {
    api_groups = ["bitnami.com"]
    resources  = ["sealedsecrets"]
    verbs      = ["get", "list", "watch", "create", "update", "patch", "delete"]
  }
}

resource "kubernetes_cluster_role_v1" "sp_access" {
  metadata {
    name = "github-sp-access"
  }

  rule {
    api_groups = [""]
    resources  = ["configmaps"]
    verbs      = ["create", "update", "delete", "get", "patch"]
  }
  rule {
    api_groups = ["bitnami.com"]
    resources  = ["sealedsecrets"]
    verbs      = ["create", "update"]
  }
  rule {
    api_groups = ["k6.io"]
    resources  = ["testruns"]
    verbs      = ["create", "update", "get", "list", "watch", "delete", "patch"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods"]
    verbs      = ["get", "list"]
  }
  rule {
    api_groups = [""]
    resources  = ["pods/log"]
    verbs      = ["get", "list"]
  }
  rule {
    api_groups = ["batch"]
    resources  = ["cronjobs"]
    verbs      = ["create", "update", "delete", "get", "patch"]
  }

  rule {
    api_groups = ["pyrra.dev"]
    resources  = ["servicelevelobjectives"]
    verbs      = ["create", "update", "delete", "get", "patch"]
  }

}

variable "k8s_rbac" {
  type = map(
    object(
      {
        namespace = string
        dev_group = string
        sp_group  = string
      }
    )
  )
  default = {
    dialogporten = {
      namespace = "dialogporten",
      dev_group = "c403060d-5c8a-41b0-8c19-84fa60d0ce18"
      sp_group  = "b22b612d-9dc5-4f8b-8816-e551749bd19c"
    }
    arbeidsflate = {
      namespace = "arbeidsflate",
      dev_group = "c403060d-5c8a-41b0-8c19-84fa60d0ce18"
      sp_group  = "b22b612d-9dc5-4f8b-8816-e551749bd19c"
    }
    correspondence = {
      namespace = "correspondence"
      dev_group = "954a4d24-8c7e-4382-9861-2b5d1a515253"
      sp_group  = "e36ca3b3-f495-45a5-bca4-4fc83424633f"
    }
    core = {
      namespace = "core"
      dev_group = "4dde4651-a9ca-4df1-9e05-216272284c7d"
      sp_group  = "e87d6f10-6fc0-4a09-a9b0-e8c994ed4052"
    }
    events = {
      namespace = "events"
      dev_group = "4dde4651-a9ca-4df1-9e05-216272284c7d"
      sp_group  = "e87d6f10-6fc0-4a09-a9b0-e8c994ed4052"
    }
    notifications = {
      namespace = "notifications"
      dev_group = "4dde4651-a9ca-4df1-9e05-216272284c7d"
      sp_group  = "e87d6f10-6fc0-4a09-a9b0-e8c994ed4052"
    }
    profil = {
      namespace = "profil"
      dev_group = "4dde4651-a9ca-4df1-9e05-216272284c7d"
      sp_group  = "e87d6f10-6fc0-4a09-a9b0-e8c994ed4052"
    }
    storage = {
      namespace = "storage"
      dev_group = "4dde4651-a9ca-4df1-9e05-216272284c7d"
      sp_group  = "e87d6f10-6fc0-4a09-a9b0-e8c994ed4052"
    }
    authentication = {
      namespace = "authentication"
      dev_group = "5c42ac79-86e2-46d0-85d3-ae751dd5f057"
      sp_group  = "328cbe61-aeb1-4782-bb36-d288c69b4f15"
    },
    "resource-registry" = {
      namespace = "resource-registry"
      dev_group = "5c42ac79-86e2-46d0-85d3-ae751dd5f057"
      sp_group  = "328cbe61-aeb1-4782-bb36-d288c69b4f15"
    },
    authorization = {
      namespace = "authorization"
      dev_group = "dcf337f1-f1ba-428e-b101-642d9d619c73"
      sp_group  = "447482ce-de4b-4081-b611-e510252c3120"
    },
    "access-management-bff" = { # TODO: Create dedicated groups
      namespace = "access-management-bff"
      dev_group = "5c42ac79-86e2-46d0-85d3-ae751dd5f057"
      sp_group  = "328cbe61-aeb1-4782-bb36-d288c69b4f15"
    },
    "access-management" = { # TODO: Create dedicated groups
      namespace = "access-management"
      dev_group = "5c42ac79-86e2-46d0-85d3-ae751dd5f057"
      sp_group  = "328cbe61-aeb1-4782-bb36-d288c69b4f15"
    },

    register = {
      namespace = "register"
      dev_group = "cd36f41f-fc41-4f07-92f3-ce7f4db7caee"
      sp_group  = "3f5467cf-ad70-430e-888e-83d2f6ed8ffe"
    },
    platform = {
      namespace = "platform"
      dev_group = "975d2ed6-f3dc-48a3-b014-8d876cb96e25"
      sp_group  = "122986e4-eb3d-4d9e-ab7d-8aec6174f332"
    }
    playwright = {
      namespace = "playwright"
      dev_group = "975d2ed6-f3dc-48a3-b014-8d876cb96e25" # TODO: Create dedicated groups
      sp_group  = "122986e4-eb3d-4d9e-ab7d-8aec6174f332"
    }
    portaler = {
      namespace = "portaler",
      dev_group = "01505bd1-7216-419d-ae24-bdad763d7e06"
      sp_group  = "3b2529e7-8fa6-48d8-a4ce-eb4683d79c0c"
    }
    broker = {
      namespace = "broker",
      dev_group = "d3ed431d-bd25-46dd-a539-48d716f47b1d"
      sp_group  = "76b9c1c2-30e5-4338-88d6-63932a26251a"
    }
    shared = {
      namespace = "shared",
      dev_group = "975d2ed6-f3dc-48a3-b014-8d876cb96e25" # TODO: Create dedicated groups
      sp_group  = "122986e4-eb3d-4d9e-ab7d-8aec6174f332"
    }
    "sanity-checks" = {
      namespace = "sanity-checks",
      dev_group = "975d2ed6-f3dc-48a3-b014-8d876cb96e25" # TODO: Create dedicated groups
      sp_group  = "122986e4-eb3d-4d9e-ab7d-8aec6174f332"
    }
  }
}

resource "kubernetes_role_binding_v1" "dev_access" {
  for_each = var.k8s_rbac

  metadata {
    name      = "dev-access"
    namespace = each.value.namespace
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "ClusterRole"
    name      = "dev-access"
  }
  subject {
    kind      = "Group"
    namespace = each.value.namespace
    name      = each.value.dev_group
  }
}

resource "kubernetes_role_binding_v1" "sp_access" {
  for_each = var.k8s_rbac

  metadata {
    name      = "github-sp-access"
    namespace = each.value.namespace
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "ClusterRole"
    name      = "github-sp-access"
  }
  subject {
    kind      = "Group"
    namespace = each.value.namespace
    name      = each.value.sp_group
  }
}
