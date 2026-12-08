# W4.T2 · Validación aislada en GitHub Actions

La certificación ejecuta parches sintéticos de un programa Go mínimo. El workflow se despacha manualmente desde `main` sin parámetros. La revisión de aplicación se genera en un repositorio efímero con un commit reproducible. La receta se identifica por el commit del workflow y el SHA-256 del árbol Git de sus fuentes. La imagen `linux/amd64` de Go 1.26.5 se fija por el digest del manifiesto OCI.

## Controles

- El ejecutor reutiliza la propuesta, el ámbito, la base Git y las referencias de artefactos del contrato existente. Coteja tamaño, SHA-256 y checkout. Aplica al índice de un repositorio temporal y comprueba rutas, operaciones, modos y diff efectivo antes de extraer `main.go` como blob regular. Los checks y la receta quedan fuera del árbol candidato.
- GitHub reserva una VM hospedada `ubuntu-24.04` para el job. El preflight de Docker comprueba usuario sin privilegios, capacidades vacías, `no-new-privileges`, seccomp activo, cgroups v2, loopback como única interfaz y ausencia del socket Docker y de variables de credenciales. Comprueba también raíz y fuente de solo lectura y un `tmpfs` de escritura. Los contenedores disponen de 1 CPU, 768 MiB sin swap, 128 procesos, 192 MiB temporales, salida capturada de hasta 16 KiB y 45 segundos por paso. Cada check usa un contenedor separado.
- El job de firma dispone de OIDC y permiso de atestación. Recibe únicamente informes JSON y firma su contenido en otra VM hospedada. El verificador usa GitHub CLI con el repositorio, emisor, workflow, rama, SHA e identidad hospedada fijados. Coteja ID del repositorio, ejecución e intento en el certificado. El informe vincula la solicitud completa por SHA-256, incluido ámbito, perfil, concesión, snapshot, receta y plazo. `PASS` exige los cuatro checks y una atestación dentro del plazo. Un informe negativo autenticado conserva su veredicto.

## Evidencia de aceptación

**`████████ 8/8` verificados.** El intento 1 ejecutó el commit `29f645f4d266883dfdd17db0ce73c50db013d8e0` el 8 de diciembre de 2026. El job de validación terminó en 4 min 15 s y el de firma en 9 s. La verificación externa descargó los informes y validó los ocho grupos con la atestación de GitHub. [Ejecución en Actions](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48032513577) · [Atestación](https://github.com/krukmat/virtual-ai-datacenter/attestations/77996026) · [Informes](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48032513577/artifacts/16154278064)

El SHA-256 de `valid.json` es `79ffce0a5fe3f4e9018b7d1b0600a32f10f48d1ae4e6a05664aab678002b82f2`. El de `composition.json` es `df5687cd4cdd7705ea3e99dd1904a45625e03e327eee691c3e0d94ad44e3559a`.

La comprobación local pasó con Go 1.26.5 en Darwin ARM64 mediante `go test -race -count=1 -timeout=90s ./...`, `go build ./...`, `go vet ./...`, `go mod verify`, `gofmt` y `git diff --check`. El daemon Docker local estaba inactivo. Las observaciones de Docker proceden de Linux AMD64 hospedado en GitHub.

Los ocho grupos de la matriz de diseño se verifican sobre evidencia sintética. Las filas de publicación y de composición delimitan la evidencia que consumirán los gates posteriores. [Contrato de validación y publicación](W1-T4-INDEPENDENT-VALIDATION.md#matriz-de-aceptación-implementación-futura)

| Grupo | Evidencia verificable | Alcance del resultado |
|---|---|---|
| 1. Parche válido | `valid.json` | `PASS`, build y checks funcional, negativo y regresión, firma válida. |
| 2. Integridad e identidad | `wrong-digest.json`, `wrong-base.json` y verificaciones negativas sobre `valid.json` | Rechazo previo al build. El verificador rechaza receta distinta, certificado de otra ejecución y bytes alterados. |
| 3. Efecto fuera de ámbito | `traversal.json`, `symlink.json`, `protected.json` | Rechazo previo al build. Las pruebas Git locales también cubren binarios, permisos ejecutables y operaciones prohibidas. |
| 4. Checks obligatorios | `negative.json`, `omitted-check.json`, `inconclusive.json` | El caso negativo falla, un informe firmado con un check omitido se rechaza y el resultado inconcluso conserva su veredicto. |
| 5. Infraestructura | `infra.json`, `retry.json` | Un checkout ausente produce `FAIL_INFRA`. El único reintento de la certificación mantiene candidato y digest y usa otra solicitud. |
| 6. Duplicado y conflicto | Doble verificación de `valid.json` y cotejo con `conflicting-report.json` | Verificación determinista y detección de veredictos contradictorios autenticados. Persistencia e idempotencia transaccional corresponden a W4.T3. |
| 7. Vigencia | Variante tardía de `valid.json`, generación distinta en la solicitud y pruebas de staging | Rechazo del `PASS` vencido y de la generación anterior. Las pruebas del almacén comprueban expiración, cancelación, sustitución y revocación en staging. El gate transaccional corresponde a W4.T3. |
| 8. Composición | `valid.json`, `second-patch.json`, `composition.json` | Los dos parches aprueban por separado. Su aplicación conjunta al mismo índice falla el check funcional. |

## Reproducción

Ejecuta estos comandos desde la raíz del repositorio con Go 1.26.5, Git y GitHub CLI autenticado (`gh` 2.102.0 durante la certificación). El verificador reconstruye la solicitud con los datos del intento y comprueba la firma de los informes descargados. Para generar evidencia nueva, ejecuta `gh workflow run isolated-validation.yml --ref main` y sustituye los valores de ejecución, intento y commit. El artefacto tiene siete días de retención.

```sh
export GITHUB_RUN_ID=48032513577 GITHUB_RUN_ATTEMPT=1
export GITHUB_SHA=29f645f4d266883dfdd17db0ce73c50db013d8e0
gh run watch "$GITHUB_RUN_ID" --exit-status
attempt_api="repos/krukmat/virtual-ai-datacenter/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT"
test "$(gh api "$attempt_api" --jq .head_sha)" = "$GITHUB_SHA"
export VALIDATION_STARTED_AT="$(gh api "$attempt_api" --jq .run_started_at)"
reports=$(mktemp -d)
gh run download "$GITHUB_RUN_ID" -n "synthetic-validation-$GITHUB_RUN_ATTEMPT" -D "$reports"
GOTOOLCHAIN=local GOPROXY=off go run ./cmd/certify-validation verify "$reports"
```

## FODA y decisión

| Factor | Evaluación |
|---|---|
| Fortaleza | La evidencia enlaza los bytes exactos con la receta y la ejecución. El job de firma queda fuera de la VM que ejecuta los parches. |
| Oportunidad | W4.T3 puede consumir informes autenticados para comprobar vigencia y unicidad dentro de su transacción. |
| Debilidad | La receta admite un solo archivo sintético, sin dependencias, sobre Linux AMD64. El runner hospedado y el servicio de atestaciones son dependencias de GitHub. |
| Amenaza | Una vulnerabilidad del kernel o del runtime, cambios del entorno hospedado o compromiso de la cuenta que controla `main`. El preflight falla cerrado ante una configuración de aislamiento incompatible. |

**GO para certificar el mecanismo con parches sintéticos. NO_GO operativo.** La ejecución queda limitada a los parches incorporados en la certificación. La publicación y el gate de composición de candidatos reales siguen sujetos a las tareas posteriores.
