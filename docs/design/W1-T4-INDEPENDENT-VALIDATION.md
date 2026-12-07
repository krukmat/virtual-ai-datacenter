# W1.T4 — Independent Validation & Publication Contract

Status: PASS de diseño. Responsable: ChatGPT. Fecha: 2026-12-07.
Dependencias: [W1.T1](W1-T1-DISTRIBUTED-TASK-CONTRACT.md), [W1.T2](W1-T2-MODEL-CAPABILITY-ACCREDITATION.md), [W1.T3](W1-T3-ASSIGNMENT-AND-RECOVERY.md). Extiende las reglas de validación existentes, sin nuevo servicio de CI, agente revisor o proveedor. El proyecto mantiene autoridad de merge.

## Fronteras

Horde recibe exclusivamente el snapshot autorizado y devuelve texto. No ejecuta el build, pruebas, herramientas o comandos del proyecto. VDC verifica contrato, correlación y publicación. El CI existente ejecuta la receta controlada por el proyecto en entorno aislado. La salida del modelo no puede elegir la receta, su entorno ni la identidad del validador. El resultado aceptado no equivale automáticamente a cambio integrado.

## Contratos mínimos

| Registro | Campos y garantía |
|---|---|
| Candidato | project_id, task_id, revision, attempt_id, generación de concesión, snapshot_digest, base_commit, profile_revision, worker/modelo observados, referencia inmutable al diff UTF-8 y SHA-256, rutas declaradas y estado nativo. Identificadores y hashes se calculan/registran por VDC, nunca se confía en valores declarados por el modelo. |
| Solicitud de validación | Referencia autorizada al candidato, base Git inmutable, digest, snapshot y dependencias, receta y versión/digest, entorno objetivo, ámbito y checks obligatorios, plazo e identidad de proyecto. Se fija un ID de ejecución/validación único. |
| Informe CI | ID de ejecución, identidad autenticada de CI, candidato y digest, base, versión de receta y entorno, checks esperados y ejecutados, resultado por check, resultado global PASS / FAIL_CANDIDATE / FAIL_INFRA / INCONCLUSIVE, referencias a evidencias y tiempos UTC. El canal autenticado debe vincular la evidencia con la ejecución exacta. |
| Publicación | ID de tarea/revisión, digest y referencia de candidato e informe, generación, versión de plan, dependencias y condición de vigencia, timestamp. Restricción de unicidad por proyecto/tarea/revisión; historial no se borra al quedar obsoleto. |
| Evidencia de integración | Conjunto exacto de candidatos aceptados, commit de composición, versiones de interfaces y receta, informe conjunto y decisión del flujo de integración. |

## Validación en cuatro pasos

1. VDC valida forma estricta, límites de tamaño y número de archivos, identidad de resultado y vigencia. Rechaza ausencia, truncamiento, contenido extra no permitido, rutas ambiguas, fuera de ámbito o inconsistentes. Guarda bytes inmutables en staging.
2. CI verifica el hash y checkout exacto; aplica el parche en entorno desechable y comprueba el efecto real (no solo la lista declarada): rutas normalizadas, creaciones/eliminaciones, cambios binarios si no están permitidos, enlaces, modos ejecutables y dependencias según política. Protege las pruebas de aceptación y configuración del runner fuera del ámbito del parche. Código generado no accede a credenciales de publicación ni a datos ajenos a la tarea. Aplica límites de tiempo, recursos, acceso al host y red del proyecto. Si no se puede garantizar el aislamiento requerido, no se ejecuta el candidato.
3. Ejecuta build y todos los checks funcionales, negativos y de regresión obligatorios en la receta fijada. Un check omitido, inconcluso o fallido impide PASS. El informe proviene de la identidad de CI autorizada, no del proceso no confiable que ejecuta el código. Los logs se conservan según política, sin secretos.
4. VDC autentica informe y coteja identidad de proyecto, receta, ejecución, commit, digest, perfil y concesión. Una transacción comprueba plazo UTC, generación vigente, revisión actual, dependencias y autorizaciones, y publica una única referencia si todos los requisitos son válidos. Duplicado idéntico devuelve referencia existente; conflicto de digest se registra y no sobrescribe. Un rechazo mantiene evidencia y no habilita dependencias.

Un fallo de infraestructura comprobado permite revalidar el mismo candidato, nunca contabilizarlo como éxito. Un fallo del candidato puede generar otro intento solo conforme a W1.T3. La incertidumbre no se convierte en PASS. Los checks no demuestran corrección universal: delimitan el comportamiento aceptado por el proyecto. Un hash demuestra integridad de bytes, no calidad ni identidad del modelo.

## Integración y obsolescencia

Una tarea dependiente consume únicamente salidas aceptadas y vigentes de la revisión referenciada. Cuando cambia la base, contrato o dependencia, las revisiones afectadas quedan obsoletas de manera transitiva. El proyecto integra el conjunto exacto de cambios, resuelve conflictos y ejecuta el gate de composición antes de merge. Si cambian las referencias, se aplica la política de nueva revisión/revalidación. No hay merge automático por parte de VDC. La validación CI normal no se atribuye al hardware ocioso de Horde.

## Matriz de aceptación (implementación futura)

| Evidencia/caso | Resultado |
|---|---|
| Parche válido, todos los checks ejecutados y aprobados, informe auténtico y vigente | Una publicación; merge todavía sujeto al gate conjunto. |
| Digest alterado, base distinta, receta o identidad no autorizada | Cero publicaciones. |
| Path traversal, enlace o cambio efectivo no autorizado, modificación de checks protegidos | Rechazo antes de ejecutar el código. |
| Test omitido, fallo negativo o informe inconcluso | No PASS. |
| Fallo de infraestructura | Revalidación acotada del mismo digest. |
| Informe duplicado idéntico vs contradictorio | Resultado idempotente vs conflicto registrado. |
| Expiración, cancelación, revocación o invalidación concurrente | Cero publicaciones de intento no vigente. |
| Parches individuales aceptados pero composición falla | Cero integración. |
| No existe CI con aislamiento, identidad y receta suficientes | NO_GO de operación; no sustituir por revisión informal. |

FODA: F: autoridad de validación independiente, integridad y trazabilidad. D: dependencia de receta adecuada y CI existente. O: reutilizar controles ordinarios y obtener coste por cambio integrado. A: código generado hostil, tests insuficientes, carrera con cambios de base. Comparación: GO para reutilizar CI existente; NO_GO para construir un CI propio, añadir revisión automática de pago o sustituir criterios verificables por un segundo LLM.

Confianza de ejecución de diseño: 93% estimada por la existencia del contrato de candidato, separación CI/VDC y casos de rechazo de W1.T1; no acredita el entorno CI real. Decisión: GO documental. NO_GO operativo hasta que el proyecto aporte receta, aislamiento, identidad y validación comprobables.
