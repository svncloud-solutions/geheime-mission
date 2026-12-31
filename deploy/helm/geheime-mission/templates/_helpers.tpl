{{- define "gm.fullname" -}}
{{- if contains .Chart.Name .Release.Name }}{{ .Release.Name | trunc 52 | trimSuffix "-" }}
{{- else }}{{ printf "%s-%s" .Release.Name .Chart.Name | trunc 52 | trimSuffix "-" }}{{ end }}
{{- end }}

{{- define "gm.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "gm.labels" -}}
{{ include "gm.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 }}
{{- end }}

{{- define "gm.image" -}}
{{- if .Values.image.digest }}{{ .Values.image.repository }}@{{ .Values.image.digest }}
{{- else }}{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}{{ end }}
{{- end }}

{{/* Eigene Liste aus den Werten, sonst leer */}}
{{- define "gm.missions" -}}
{{- with .Values.missions }}
{{- if or .saetze .reaktionen .aufgaben }}
{{- if .existingConfigMap }}{{ fail "\n\nmissions: Entweder saetze/reaktionen/aufgaben oder existingConfigMap angeben, nicht beides.\n" }}{{ end }}
{{- dict "saetze" (.saetze | default list) "reaktionen" (.reaktionen | default list) "aufgaben" (.aufgaben | default list) | toPrettyJson }}
{{- end }}
{{- end }}
{{- end }}
