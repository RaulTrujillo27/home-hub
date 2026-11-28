<#
.SYNOPSIS
  Crea (o actualiza) todas las etiquetas de docs/WORKFLOW.md seccion 2. Idempotente.
.PARAMETER DryRun
  Solo imprime los comandos; no llama a gh.
.EXAMPLE
  .\scripts\labels.ps1 -DryRun
#>
param(
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'

# Colores por familia (sin '#')
$estado   = 'FBCA04'  # estado
$tipo     = '1D76DB'  # tipo
$modulo   = '0E8A16'  # modulo / area
$impact   = 'B60205'
$relevance= 'D93F0B'
$urgency  = 'E99695'
$effort   = '5319E7'
$risk     = 'F9D0C4'
$priority = '000000'

$labels = @(
    # Estado
    @('unclassified', $estado, 'Sin triage'),
    @('triaged', $estado, 'Clasificada y puntuada, a la espera de ready'),
    @('ready', $estado, 'Aprobada por el propietario para implementar'),
    @('in-progress', $estado, 'En implementacion'),
    @('needs-info', $estado, 'Faltan datos para continuar'),
    @('blocked', $estado, 'Bloqueada por otra issue o decision'),
    # Tipo
    @('type:bug', $tipo, 'Algo no funciona como deberia'),
    @('type:feature', $tipo, 'Funcionalidad nueva en un modulo existente'),
    @('type:new-module', $tipo, 'Herramienta o modulo nuevo'),
    @('type:chore', $tipo, 'Tarea de mantenimiento'),
    @('type:tech-debt', $tipo, 'Deuda tecnica'),
    @('type:security', $tipo, 'Seguridad'),
    # Modulo / area
    @('module:core', $modulo, 'Identidad, casas, invitaciones, shell y panel'),
    @('module:shopping', $modulo, 'Lista de la compra'),
    @('module:chores', $modulo, 'Tareas del hogar'),
    @('module:expenses', $modulo, 'Gastos compartidos'),
    @('module:meals', $modulo, 'Menu y recetas'),
    @('area:pwa', $modulo, 'PWA, offline y notificaciones push'),
    @('area:deploy', $modulo, 'Despliegue y backups'),
    @('area:mobile', $modulo, 'App nativa con Capacitor'),
    @('area:workflow', $modulo, 'Flujo de trabajo, agentes y comandos'),
    # Impact
    @('impact:low', $impact, 'Impacto bajo'),
    @('impact:medium', $impact, 'Impacto medio'),
    @('impact:high', $impact, 'Impacto alto'),
    @('impact:critical', $impact, 'Impacto critico'),
    # Relevance
    @('relevance:low', $relevance, 'Relevancia baja'),
    @('relevance:medium', $relevance, 'Relevancia media'),
    @('relevance:high', $relevance, 'Relevancia alta'),
    # Urgency
    @('urgency:low', $urgency, 'Urgencia baja'),
    @('urgency:medium', $urgency, 'Urgencia media'),
    @('urgency:high', $urgency, 'Urgencia alta'),
    @('urgency:critical', $urgency, 'Urgencia critica'),
    # Effort
    @('effort:xs', $effort, 'Esfuerzo muy pequeno'),
    @('effort:s', $effort, 'Esfuerzo pequeno'),
    @('effort:m', $effort, 'Esfuerzo medio'),
    @('effort:l', $effort, 'Esfuerzo grande'),
    @('effort:xl', $effort, 'Esfuerzo muy grande'),
    # Risk
    @('risk:low', $risk, 'Riesgo bajo'),
    @('risk:medium', $risk, 'Riesgo medio'),
    @('risk:high', $risk, 'Riesgo alto'),
    # Prioridad
    @('priority:immediate', $priority, 'Prioridad inmediata (score 8 o mas)'),
    @('priority:high', $priority, 'Prioridad alta (score 5-7)'),
    @('priority:normal', $priority, 'Prioridad normal (score 2-4)'),
    @('priority:low', $priority, 'Prioridad baja (score 1 o menos)')
)

foreach ($l in $labels) {
    $name = $l[0]
    $color = $l[1]
    $desc = $l[2]
    if ($DryRun) {
        Write-Host "[DryRun] gh label create $name --color $color --description `"$desc`" --force"
    }
    else {
        gh label create $name --color $color --description $desc --force
        if ($LASTEXITCODE -ne 0) {
            throw "Fallo al crear la etiqueta $name"
        }
    }
}

Write-Host "Etiquetas procesadas: $($labels.Count)"
