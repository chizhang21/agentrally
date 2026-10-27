{{/* Leave space for component and retained-resource suffixes. */}}
{{- define "agentrally.releaseName" -}}
{{- if gt (len .Release.Name) 39 -}}
{{- printf "%s-%s" (.Release.Name | trunc 30 | trimSuffix "-") (.Release.Name | sha256sum | trunc 8) -}}
{{- else -}}
{{- .Release.Name -}}
{{- end -}}
{{- end -}}

{{- define "agentrally.backend.fullname" -}}
{{- printf "%s-backend" (include "agentrally.releaseName" .) -}}
{{- end -}}

{{- define "agentrally.ui.fullname" -}}
{{- printf "%s-ui" (include "agentrally.releaseName" .) -}}
{{- end -}}

{{- define "agentrally.toolGateway.fullname" -}}
{{- printf "%s-tool-gateway" (include "agentrally.releaseName" .) -}}
{{- end -}}
{{- define "agentrally.toolGateway.secret" -}}
{{- default (printf "%s-control" (include "agentrally.toolGateway.fullname" .)) .Values.toolGateway.existingSecret -}}
{{- end -}}
{{- define "agentrally.toolGateway.syncEnv" -}}
- name: AGENTRALLY_TOOL_GATEWAY_CONTROL_URL
  value: {{ printf "http://%s:8082" (include "agentrally.backend.fullname" .) | quote }}
- name: AGENTRALLY_TOOL_GATEWAY_CONTROL_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "agentrally.toolGateway.secret" . }}
      key: control-token
- { name: AGENTRALLY_TOOL_GATEWAY_CONFIG_PATH, value: /etc/agentgateway/config.json }
{{- end -}}

{{- define "agentrally.backend.bootstrapSecret" -}}
{{- default (printf "%s-bootstrap-admin" (include "agentrally.backend.fullname" .)) .Values.backend.auth.bootstrapAdminSecret -}}
{{- end -}}

{{- define "agentrally.ui.backendURL" -}}
{{- default (printf "http://%s:%v" (include "agentrally.backend.fullname" .) .Values.backend.service.port) .Values.ui.orchestrator.url -}}
{{- end -}}
