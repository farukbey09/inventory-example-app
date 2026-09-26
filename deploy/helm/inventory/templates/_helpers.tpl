{{/*
Chart name, overridable.
*/}}
{{- define "inventory.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Release-qualified name. Two releases of this chart can then live in one namespace
without their Services colliding.
*/}}
{{- define "inventory.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else if contains (include "inventory.name" .) .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "inventory.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{/*
Labels every object carries. app.kubernetes.io/* are the conventional ones, which
is what lets `kubectl get all -l app.kubernetes.io/instance=<release>` find the
whole release.
*/}}
{{- define "inventory.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/name: {{ include "inventory.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: inventory
{{- end -}}

{{/*
Selector labels for one component. These must never include version or chart
labels: a Deployment's selector is immutable, so a chart upgrade that changed them
would fail the upgrade.
*/}}
{{- define "inventory.selectorLabels" -}}
app.kubernetes.io/name: {{ include "inventory.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .name }}
{{- end -}}

{{/*
Service name for a component, e.g. "inventory-user-service".
*/}}
{{- define "inventory.componentName" -}}
{{- printf "%s-%s" (include "inventory.fullname" .root) .name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Name of the Secret holding every credential this release needs.
*/}}
{{- define "inventory.secretName" -}}
{{- printf "%s-secrets" (include "inventory.fullname" .) -}}
{{- end -}}

{{/*
PostgreSQL headless Service name. A StatefulSet needs a headless Service so each
pod gets a stable DNS name.
*/}}
{{- define "inventory.postgresService" -}}
{{- printf "%s-postgres" (include "inventory.fullname" .) -}}
{{- end -}}

{{/*
A DSN for one database. Built here so the password stays in a single place and the
Secret is the only object that holds it.
*/}}
{{- define "inventory.dsn" -}}
{{- printf "postgres://%s:%s@%s:5432/%s?sslmode=disable" .root.Values.postgres.user .root.Values.secrets.postgresPassword (include "inventory.postgresService" .root) .database -}}
{{- end -}}
