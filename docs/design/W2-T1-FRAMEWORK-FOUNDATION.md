# W2.T1 — Base del framework

8 de diciembre de 2026 · [Decisión tecnológica y gate previo](W2-T1-TECHNOLOGY-DECISION.md) · [Roadmap aprobado](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md)

## Tipos de la base

`internal/contracts` es el único paquete. Lo consume código del módulo y carece de dependencias de terceros. La correspondencia con el manifiesto lógico de [W1.T1](W1-T1-DISTRIBUTED-TASK-CONTRACT.md#contrato-de-la-unidad-y-del-resultado) es la siguiente.

| Contrato W1 | Tipo Go y semántica |
| --- | --- |
| `schema_version`, `project_id`, `event_id`, `plan_revision`, `task_id`, `revision` | `TaskManifest.SchemaVersion` fija la versión lógica v1. `TaskRevision` agrupa proyecto, tarea y revisión. `EventID` se cualifica por proyecto y `PlanRevision` queda separado. Las revisiones son ordinales positivos. |
| `base`, `context` | `GitBase` contiene repositorio y commit completo. `TaskContext` contiene el objetivo y referencias `ArtifactRef` con ubicación, SHA-256 de 32 bytes y tamaño en bytes. El snapshot resolverá los bytes autorizados, incluido el mensaje renderizado. |
| `dependencies` | `Dependency` fija la revisión de la tarea, el identificador de salida y su contrato. El digest esperado puede venir en el manifiesto. Al resolver el snapshot se exige el digest concreto y se coteja con el esperado cuando se haya declarado. |
| `requirements` | `TaskRequirements` conserva clase, impacto, herramientas, dificultad, límites de tokens, formato y procedencia exigida. `DataPolicy` fija destinos por servicio, workers permitidos en ese servicio y retención máxima. |
| `change_scope` | `ChangeScope` conserva rutas y operaciones, exclusiones, máximos de archivos y bytes y permiso de cambio de dependencias. El gate de admisión deberá imponer la protección de pruebas, políticas y configuración de CI. |
| `acceptance` | `AcceptanceCriteria` referencia de forma verificable la receta, su entorno y el gate de integración. `AcceptanceCheck` conserva ID y resultado esperado según la receta. |
| `budget` | `TaskBudget` expresa plazo absoluto UTC con `time.Time`, ventanas con `time.Duration` y máximos enteros para intentos, replanificaciones, tokens y validaciones. `CreditLimit` expresa unidades enteras cuya escala debe identificar la política. |
| Estado de revisión | `RevisionState` conserva el vocabulario de W1.T1 y W1.T3. La transición según causa pertenece al coordinador. |
| Propuesta del modelo | `PatchProposal` representa exactamente las claves JSON `patch` y `files`. El contrato requiere diff unificado UTF-8 no vacío y rutas relativas únicas. La forma Go no valida el contenido ni le otorga autoridad. |

El manifiesto es un valor interno de Go. La serialización externa del manifiesto, la validación y la copia inmutable corresponden a sus límites de entrada y persistencia. Los slices y punteros pueden compartir memoria con quien los construyó. La admisión deberá comprobar versión, presencia, rangos, política y referencias, y fijar una copia independiente antes de persistir. La estructura del parche tampoco equivale a un decodificador estricto. El adaptador deberá rechazar campos desconocidos, repetidos o ausentes y estados nativos incompatibles. Staging y CI comprobarán el efecto real sobre la base autorizada.

## Contratos que concretan las siguientes tareas

| Tarea | Contrato y responsabilidad |
| --- | --- |
| W2.T2 · Adaptador productor | Mapeo del contrato nativo fijado de submit, status, cancel, `operation_key`, correlación y errores. La API entrega material para interpretar `PatchProposal`. Instancia, cuenta, identidad nativa y cuerpo exacto de la petición quedan fuera del manifiesto. Pruebas contra respuestas controladas, con transporte HTTP local o sustituido. |
| W2.T3 · Perfiles | Perfil por ID y revisión con clase, límites, variante y evidencia de aceptación, aprobación, vigencia y revocación. Las observaciones de capacidad y procedencia conservan su fuente. [W1.T2](W1-T2-MODEL-CAPABILITY-ACCREDITATION.md) |
| W3.T1–T4 · Estado y recuperación | Snapshot por revisión con bytes autorizados y digests. Intento por ID y generación con vencimiento, snapshot, solicitud, perfil, destino y correlación. La persistencia transaccional aplica unicidad e historial. [W1.T3](W1-T3-ASSIGNMENT-AND-RECOVERY.md) |
| W4.T1–T3 · Validación y publicación | Candidato ligado a revisión, intento, generación, perfil, snapshot, base y digest. La solicitud fija candidato, ámbito, receta y ejecución. El informe autenticado identifica ejecución, CI, checks y resultado (`PASS`, `FAIL_CANDIDATE`, `FAIL_INFRA`, `INCONCLUSIVE`). La publicación fija un candidato validado y vigente por revisión. El proyecto conserva la decisión de integración. [W1.T4](W1-T4-INDEPENDENT-VALIDATION.md) |

El siguiente encargo elegible para reevaluación es W2.T2. Su gate requiere verificar el contrato upstream fijado y concretar las pruebas del adaptador con el módulo disponible. El GO de W2.T1 corresponde a la base del framework. La activación operativa sigue en **NO_GO** según W1.T5.

## Verificación y entrega

`███░░ 3/5` Stack registrado en `7cf737d` y paquete compilado en macOS ARM64 con `GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 go build ./...`. `go.mod`, los contratos y el README están en `framework/foundation`. Codex completa las pruebas de contrato, la compilación cruzada y la publicación. Queda el 91 % de la ventana de 5 h (04:14) y el 50 % de la semanal (10 de diciembre, 08:38), hora de Madrid.

`████░ 4/5` Base verificada con Go 1.26.5. Los comandos de Go se ejecutaron con `GOTOOLCHAIN=local` y `GOPROXY=off`. Paso pendiente de este hito a la entrega: publicar `framework/foundation` y comprobar el HEAD remoto contra el commit local en el PR hacia `main`.

| Comprobación | Resultado observable |
| --- | --- |
| `CGO_ENABLED=0 go test -count=1 -v ./...` | PASS de las dos pruebas en macOS ARM64. Se verifican las claves JSON y el ciclo de codificación de `PatchProposal`, y los 11 valores de `RevisionState`. |
| `CGO_ENABLED=0 go build ./...` y `CGO_ENABLED=0 go vet ./...` | PASS en macOS ARM64. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...` y `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...` | PASS de compilación cruzada para ambos destinos. La ejecución de las pruebas se verificó en macOS ARM64. |
| `gofmt -l internal/contracts`, `go list -m all` y `go mod tidy -diff` | Sin cambios de formato, solo el módulo de VDC y sin diferencias de módulos. |
