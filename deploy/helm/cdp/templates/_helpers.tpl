{{- define "cdp.labels" -}}
app.kubernetes.io/name: {{ .name }}
app.kubernetes.io/part-of: cdp
app.kubernetes.io/managed-by: {{ $.Release.Service }}
helm.sh/chart: {{ $.Chart.Name }}-{{ $.Chart.Version }}
{{- end -}}
