{{/* Common helpers for the Airlock chart. */}}

{{- define "airlock.fullname" -}}
{{- if contains "airlock" .Release.Name -}}{{ .Release.Name | trunc 40 | trimSuffix "-" }}{{- else -}}{{ printf "%s-airlock" .Release.Name | trunc 40 | trimSuffix "-" }}{{- end -}}
{{- end -}}

{{- define "airlock.labels" -}}
app.kubernetes.io/name: airlock
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}

{{- define "airlock.selector" -}}
app.kubernetes.io/name: airlock
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{/* image: (dict "img" .Values.images.x "root" $) → registry/repository:tag or @digest (digest wins). */}}
{{- define "airlock.image" -}}
{{- $reg := .root.Values.global.imageRegistry -}}
{{- $repo := .img.repository -}}
{{- if $reg -}}{{- $repo = printf "%s/%s" (trimSuffix "/" $reg) $repo -}}{{- end -}}
{{- if .img.digest -}}{{ $repo }}@{{ .img.digest }}{{- else -}}{{ $repo }}:{{ .img.tag | default .root.Chart.AppVersion }}{{- end -}}
{{- end -}}

{{- define "airlock.pullSecrets" -}}
{{- with .Values.global.imagePullSecrets }}
imagePullSecrets:
{{- range . }}
  - name: {{ . }}
{{- end }}
{{- end }}
{{- end -}}

{{/* Restricted container security context shared by Airlock's own containers. */}}
{{- define "airlock.containerSecurity" -}}
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  runAsGroup: 65532
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities: {drop: [ALL]}
  seccompProfile: {type: RuntimeDefault}
{{- end -}}

{{- define "airlock.secretName" -}}
{{- required "secrets.existingSecret is required (a Secret with the Core's secret files)" .Values.secrets.existingSecret -}}
{{- end -}}

{{- define "airlock.configMapName" -}}
{{- if .Values.existingConfigMap -}}{{ .Values.existingConfigMap }}{{- else -}}{{ include "airlock.fullname" . }}-config{{- end -}}
{{- end -}}

{{- define "airlock.caConfigMapName" -}}
{{- if .Values.global.caBundle.existingConfigMap -}}{{ .Values.global.caBundle.existingConfigMap }}{{- else if .Values.global.caBundle.inline -}}{{ include "airlock.fullname" . }}-ca{{- end -}}
{{- end -}}

{{- define "airlock.coreURL" -}}
http://{{ include "airlock.fullname" . }}-core:7000
{{- end -}}

{{- define "airlock.dbHost" -}}
{{- if .Values.postgresql.enabled -}}{{ include "airlock.fullname" . }}-postgresql{{- else -}}{{ required "database.host is required (or postgresql.enabled)" .Values.database.host }}{{- end -}}
{{- end -}}
