resource "kubernetes_manifest" "testudo_service_monitor" {
  manifest = yamldecode(<<EOT
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: testudo
  namespace: ${kubernetes_namespace.testudo.metadata[0].name}
  labels:
    app.kubernetes.io/name: testudo
    release: ${helm_release.kube_prometheus_stack.name}
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: testudo
  endpoints:
    - port: http
      path: /metrics
  EOT
  )
}
