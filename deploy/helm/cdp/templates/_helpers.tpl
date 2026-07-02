{{/*
Fully-qualified image reference for a service, e.g. ko.local/gateway:dev.
Usage: {{ include "cdp.image" (dict "repo" .Values.gateway.image "root" .) }}
*/}}
{{- define "cdp.image" -}}
{{- $root := .root -}}
{{- with $root.Values.image.registry }}{{ . }}/{{ end }}{{ .repo }}:{{ $root.Values.image.tag }}
{{- end -}}
