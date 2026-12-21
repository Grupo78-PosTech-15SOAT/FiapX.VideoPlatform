{{/* Rótulos comuns. Uso: include "fiapx.labels" (dict "name" "auth-service" "root" $) */}}
{{- define "fiapx.labels" -}}
app.kubernetes.io/name: {{ .name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/part-of: fiapx
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
{{- end }}

{{- define "fiapx.selector" -}}
app.kubernetes.io/name: {{ .name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- end }}

{{- define "fiapx.image" -}}
{{ .root.Values.image.registry }}/fiapx-{{ .name }}:{{ .root.Values.image.tag }}
{{- end }}

{{/* Variável de ambiente lida do Secret. Uso: include "fiapx.secretEnv" (dict "name" "JWT_SECRET" "key" "jwt-secret") */}}
{{- define "fiapx.secretEnv" -}}
- name: {{ .name }}
  valueFrom:
    secretKeyRef: { name: fiapx-secrets, key: {{ .key }} }
{{- end }}

{{- define "fiapx.rabbitmqEnv" -}}
{{ include "fiapx.secretEnv" (dict "name" "RABBITMQ_URL" "key" "rabbitmq-url") }}
{{- end }}

{{- define "fiapx.minioEnv" -}}
- { name: MINIO_ENDPOINT, value: "minio:9000" }
- { name: MINIO_BUCKET, value: fiapx-videos }
{{ include "fiapx.secretEnv" (dict "name" "MINIO_ACCESS_KEY" "key" "minio-user") }}
{{ include "fiapx.secretEnv" (dict "name" "MINIO_SECRET_KEY" "key" "minio-password") }}
{{- end }}

{{/* O servidor HTTP só sobe depois de conectar ao banco e ao storage, por isso a startupProbe tolera 2 min. */}}
{{- define "fiapx.probes" -}}
startupProbe:
  httpGet: { path: /health, port: http }
  periodSeconds: 2
  failureThreshold: 60
readinessProbe:
  httpGet: { path: /health, port: http }
  periodSeconds: 5
livenessProbe:
  httpGet: { path: /health, port: http }
  periodSeconds: 15
  timeoutSeconds: 5
{{- end }}

{{- define "fiapx.containerSecurity" -}}
securityContext:
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities: { drop: [ALL] }
{{- end }}
