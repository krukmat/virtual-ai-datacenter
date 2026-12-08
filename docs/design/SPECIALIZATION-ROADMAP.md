# VDC — Ruta crítica de especialización

Fecha: 2026-12-08. Base revisada: `2246a1157dbd54408fcd43606cd99a5117572245`. Responsable de planificación y revisión: ChatGPT. Implementación: Codex.
**Plan vigente. El ajuste CP3 siguiente prevalece sobre la política de acreditación obligatoria y los requisitos históricos contradictorios; conserva las evidencias anteriores.**

## Ajuste vigente CP3 — compatibilidad sin acreditación previa obligatoria (2026-12-08)

**Decisión aprobada por el operador.** Para el alcance inicial ya certificado (parches públicos acotados, reversibles, de bajo impacto y con pruebas protegidas suficientes), se elimina la obligación de historial de aptitud previo, umbral estadístico de aciertos y selección manual de modelos. Esta sección prevalece sobre cualquier requisito contradictorio de W1.T1–T5, W2–W5 y los apartados históricos de este roadmap, exclusivamente en esa política. No modifica la frontera de confianza ni amplía lenguajes, repositorios, recetas o clases. Fuera del alcance inicial no se admite trabajo por esta vía.

### Política mínima

- El operador autoriza tarea, datos, instancia, workers, receta, plazo y presupuesto. Los límites de contexto y salida, formato estricto, ausencia de herramientas y retención deben ser compatibles. La disponibilidad declarada es una señal, no prueba de ociosidad, pesos o calidad. Sin compatibilidad o autorización, cero solicitudes.
- Reutilizar el registro de perfiles como registro técnico de compatibilidad/autorización versionado, vigente y revocable. Distinguir explícitamente registro compatible (sin evidencia histórica requerida) de acreditado (evidencia previa auténtica, opcional y no bloqueante para esta clase). No crear evidencia ficticia, no rellenar configuración desconocida como si estuviera verificada, no convertir catálogo en acreditación. No eliminar los controles de identidad, scope, vigencia o revocación. Conservar lectura y comportamiento de registros acreditados históricos.
- No hay shortlist estratégica, evaluación comparativa ni elección manual obligatoria. El identificador de modelo que requiere la API chat actual se resuelve en el flujo técnico a partir de opciones compatibles declaradas por la instancia y autorizadas por la política del operador, usando datos de capacidad disponibles y el matching nativo de Horde. No enviar un identificador vacío ni inventar alias o endpoints. Reutilizar entradas del operador si contienen la observación necesaria; un desempate determinista entre elegibles basta si la API exige un único nombre. No construir un catálogo, servicio de descubrimiento permanente ni motor de ranking. Si no se conoce compatibilidad suficiente, bloquear con causa técnica, no por falta de historial.
- Fijar modelo solicitado, worker allowlist, límites, snapshot, autorización y solicitud exacta antes del envío; verificar procedencia reportada por Horde y conservar la misma identidad en recuperación. Mantener controles de contexto, presupuesto, expiración, cancelación, efecto del parche y autenticación de CI. No habilitar tráfico público con datos privados. No eliminar autorización explícita de activación.
- La validación independiente de cada candidato es obligatoria. Rechazo funcional no permite publicación ni reintentos automáticos. Registrar resultados ordinarios ya producidos (modelo/worker observados, PASS/FAIL, coste y tiempo) aprovechando registros existentes. No construir sistema de reputación, aprendizaje, ranking, benchmarks ni campañas para acreditar modelos. No confundir aceptación de un parche con aptitud general.
- La regla personal de confianza de ejecución >85% para subtareas de implementación se mantiene; no se traduce en un umbral de calidad de modelos para estos parches.

### Ruta crítica restante

| Paso | Responsable | Dependencia y aceptación | Confianza |
| --- | --- | --- | --- |
| CP3-A — Ajuste único de admisión por compatibilidad | Codex | **PASS.** Registro versionado, selección determinista, transporte controlado y regresiones de autorización, recuperación y publicación. [Evidencia](#aceptación-de-cp3-a-2026-12-08). | 95 % registro, 93 % admisión y recuperación, 95 % verificación y publicación. |
| CP3-B — Elegibilidad y activación | ChatGPT + operador | CP3-A PASS. Confirmar instancia/pool compatibles y autorizados, receta y repositorio elegibles, contexto y presupuesto acotados, condiciones reales de disponibilidad/ociosidad y autorización expresa de activación. No pedir corpus, benchmark, shortlist ni acreditación previa. Si falta una condición necesaria, NO_GO operativo; no abrir desarrollo adicional. | NE hasta evidencia real. |
| CP3-C — Valor operativo | ChatGPT + Codex | CP3-B GO. Solo trabajo ordinario autorizado dentro del alcance, contabilizar resultados, capacidad útil, coste total y esfuerzo de mantenedor frente al flujo habitual. Sin evidencia comparable de aporte, NO_GO para ampliar inversión. | NE hasta evidencia real. |

**Reutilización y límites del cambio:** la obligatoriedad actual no está solo en el registro: `internal/profiles/profile.go` exige Evidence y variante completa; `internal/store/admission.go` exige activeProfile, scope y variante; `cmd/vdc-batch/batch.go` resuelve el modelo desde el perfil; `internal/horde/request.go` exige un nombre y status.go coteja la respuesta; leases, dispatch, staging y VerifyEvidence mantienen referencias de perfil. Conservar referencias y autorización vigente; no simular acreditaciones ni saltarse controles downstream. No introducir otro almacén o scheduler. Codex debe ratificar >85% antes de ejecutar; si no, simplificar/replantear sin aumentar alcance. Sin esperar GO intermedio.

**Progreso:** CP1-A, CP1-B y CP2 conservan PASS histórico 3/3. CP3-A PASS (1/1). CP3-B requiere evidencia operativa y autorización expresa. CP3-C depende de CP3-B. Global de alto nivel 3/4 (75 %, no ponderado). **Desarrollo congelado.**

FODA: F: reutilización del núcleo y de CI independiente; D: riesgo de más candidatos fallidos y costes de validación; O: evitar la barrera de arranque y usar más capacidad compatible; A: declaraciones inexactas, disponibilidad y coste de rechazos. **GO para quitar el requisito universal y ejecutar solo el ajuste focal sujeto a confianza >85%. NO_GO para tráfico real antes de CP3-B, eliminar garantías de seguridad o ampliar el framework.** No se ejecutan inferencias ni pruebas en esta actualización documental.

## Propuesta de valor y perímetro

Backend de contribuciones de software verificadas sobre capacidad de inferencia voluntaria y heterogénea, con registros técnicos autorizados y sin acceso directo de los workers a Git, credenciales, herramientas o ejecución del proyecto. Complementa el flujo de desarrollo existente. El cliente aporta tareas, contexto autorizado, reglas y autoridad de integración; AI Horde conserva cola, matching y política idle en workers/supervisor. VDC conserva admisión, correlación, recuperación y publicación. No promete confidencialidad del contexto enviado al servidor/worker.

Primer alcance útil: lotes de cambios de mantenimiento independientes, acotados, reversibles y con criterios de aceptación deterministas en repositorios públicos expresamente autorizados. Ejemplos: migraciones locales de APIs con variantes semánticas, correcciones repetitivas que requieren interpretar contexto y cambios compatibles con una receta existente. No sustituir codemods, linters o herramientas deterministas cuando ya resuelvan el mismo trabajo. Mantener el grafo existente para dependencias, sin desarrollar planificador autónomo. Cada contribución se valida y publica individualmente; integración final por el proyecto y su CI. No se habilita el gate VDC de composición multiparche sin resolver A03; preservar código y evidencia como funcionalidad diferida, sin borrar ni marcar PASS. Cambios de base/contratos siguen invalidando revisiones afectadas.

Hipótesis de valor (no evidencia económica): aprovechar capacidad que no requiere que cada mantenedor compre inferencia adicional, absorber lotes paralelizables y reducir revisión de resultados incompatibles con criterios comprobables. Los orquestadores existentes resuelven planificación y coordinación general; la frontera texto-parche y la aceptación independiente constituyen el enfoque especializado. No exigir superar a Codex/Claude en calidad global. No acoplarse a Hamster Horde o agentd antes de que exista necesidad concreta de integración. Una interfaz de archivos/CLI basta.

## Inventario y reutilización

Revisados el árbol de main, contratos, runner, verificador, workflow, despacho, publicación y roadmap. Siete paquetes internos, un comando de certificación sintética y un workflow existente. No existe aún CLI de consumo ordinario. La validación actual solo acepta main.go y SyntheticChecks; VerifyEvidence fija repositorio, workflow e identidad numérica de VDC. No es un validador multi-repo certificado.

| Componente | Decisión | Evidencia y límite |
| --- | --- | --- |
| internal/contracts | Conservar | Identidad, base, contexto, requisitos, ámbito, receta y presupuesto ya tipados. |
| internal/horde | Conservar | API chat nativa, allowlist, operation_key, correlación y respuesta estricta. No otro proveedor ni runtime. |
| internal/profiles | Conservar | Compatibilidad, evidencia opcional, variante, vigencia y autorización. No inventar evidencia ni usar catálogo como acreditación. |
| internal/artifacts | Conservar | Preflight, límites, rutas y digest; CI verifica efecto real. |
| internal/plans | Conservar sin expansión | DAG e invalidación; cliente define plan. No motor de planificación. |
| internal/store | Reutilizar | Eventos, revisiones, snapshots, concesiones, despacho, staging y publicación. A01/A02 focales; no nuevo almacén. |
| internal/validation | Adaptar acotadamente | Reutilizar aislamiento, cotejo de efecto y atestación; primera receta de repositorio Go con dependencias ya disponibles, sin red del candidato, tests protegidos. Identidad de CI aprobada independiente de los datos del candidato. |
| cmd/certify-validation y workflow | Conservar evidencia y reutilizar patrones | Certificación sintética W4.T2, no ejecución de mantenimiento ordinario. No repetir W4.T2 ni copiar todas las fixtures. |

Preservar todo el código, pruebas e historia. No generalizar a otros lenguajes, servidores CI, repositorios privados, autenticación de terceros, UI, marketplace, scheduler hardware, entrenamiento o agentes nuevos. Conservar controles de autorización, compatibilidad, vigencia, aislamiento e integridad; la acreditación previa deja de ser obligatoria en el alcance inicial.

## Ruta crítica — dos líneas y un único gate de entrega

```mermaid
flowchart TD
    B[Base existente 2246a11] --> A[CP1-A: validación utilizable y A01/A02]
    B --> C[CP1-B: interfaz de lote y reanudación]
    A --> G[CP2: aceptación integrada y revisión focal]
    C --> G
    G --> R[Entrega funcional acotada]
    R --> O[CP3: gate de activación y valor con trabajo autorizado]
```

Congelar contrato común al inicio de CP1: manifiestos/refs existentes, estados y formato de salida. Separar archivos de runner/verificador/validación del comando consumidor; integrar en serie cambios compartidos del store. No lanzar un nuevo ciclo de auditoría o investigación. Preparación y aceptación ordinarias del producto, no piloto, PoC o benchmark.

| Task | Responsable | Dependencia | Criterio de aceptación y valor | Confianza |
| --- | --- | --- | --- | --- |
| CP1-A (absorbe A01/A02 y adaptación W4) | Codex | Base + contrato común | Corregir ExpectedResult sin recortar; una solicitud durable de validación por candidato reservada antes de ejecución y vinculada al run/intento; sin reintento automático. Reutilizar runner y atestación para una receta de repositorio Go público autorizable (primera referencia técnica: repositorio VDC, que ya usa Go stdlib; no afirmar que sus correcciones sean un caso comercial). Cotejar base, efecto real, ámbito, tests protegidos, receta y límites; admitir exclusivamente identidad de CI fijada por configuración confiable, no por el candidato. CI manual autorizado, transferencia de contexto/parche solo si expresamente público/autorizado. Demostrar rechazo de digest/ámbito/ejecución incorrectos y cero aceptación no autorizada. Mantener receta sintética histórica. | A01 97 % preliminar por contradicción localizada. Diseño acotado 92 % por runner, store y verificador existentes; implementación NE hasta revisar contrato, permisos y toolchain. |
| CP1-B (consumo, parte W5.T1) | Codex | Base + contrato común, paralela a CP1-A | Comando CLI del repositorio (nombre y verbos concretos fijados en contrato) que recibe lote de manifiestos, registra evento/snapshot, usa perfiles aprobados, admite y avanza tareas elegibles, reanuda el mismo estado tras interrupción y exporta parche exacto, estado, digest y evidencia de aceptación. Usar APIs internas existentes; no servicio, nuevo motor de tareas ni API de terceros. Permitir varias solicitudes Horde simultáneas sin duplicar intentos. Mostrar motivos de bloqueo, sin fallback automático; credenciales fuera de manifiestos/logs. Usar transporte controlado en aceptación sin inferencia real. | Diseño 93 % por APIs existentes RecordEvent, RecordRevision, PinSnapshot, AdmitAndReserve, AdvanceDispatch, StageCandidate, PublishCandidate y LookupPublication; implementación NE hasta ratificar. |
| CP2 (W4.T4/W5.T1, alcance acotado) | Codex implementa; ChatGPT revisa | CP1-A y CP1-B | Una aceptación integrada de lote con dos tareas independientes simultáneamente en curso, perfiles de fixture autorizados, recuperación de intento, verificación auténtica de la receta acotada y publicación única de resultados independientes. Rechazo de tarea sin perfil, resultado tardío o alterado e informe no autorizado; revalidación por consumidor si cambia base antes de merge. Usar pruebas de regresión existentes, ejecutar solo comprobaciones nuevas necesarias para este recorrido. README con comandos reproducibles, requisitos y límites. No auto-merge ni certificación multiparche; A03 diferido. ChatGPT revisa el diff y evidencias una sola vez; resolver bloqueantes dentro de la entrega. | NE hasta integración y entorno. |
| CP3 (W5.T2–T3) | ChatGPT + Codex | CP2 + ajuste CP3-A | Aplicar CP3-A/B/C de la sección vigente; sin acreditación previa, conservar compatibilidad, autorización y presupuesto. Medir solo trabajo ordinario autorizado. | NE para operación. |

La confianza de diseño es estimación argumentada, no probabilidad de éxito medida. Codex reevalúa cada subtarea de ejecución con entorno y contratos concretos; solo ejecuta si >85 %, replantea las demás. No espera autorización intermedia. Si aparece una dependencia indispensable fuera del alcance, documentar bloqueo y no abrir otra fase genérica.

## Stop conditions y decisión

No repetir R1: la rentabilidad de una corrección aislada en VDC no decide la utilidad del backend. La incertidumbre operativa no bloquea la entrega técnica acotada, pero sí bloquea tráfico real. Antes de ampliar esfuerzo revisar únicamente evidencia ya disponible; si no hay capacidad compatible/perímetro autorizados, informar bloqueo CP3-B y detener inversión tras CP3-A. No generar benchmarks ni invertir en infraestructura. La única excepción a autonomía es autorización expresa de activación y cambios de alcance/recursos.

Tras CP2 congelar funcionalidades salvo el ajuste focal CP3-A aprobado. Tras trabajo ordinario autorizado, solo continuar si se observa valor concreto: más contribuciones integradas con el mismo esfuerzo de mantenedor, menor coste total por contribución integrada, o mayor capacidad útil a un plazo aceptable sin degradar calidad ni seguridad. Documentar la línea base y los datos reales; sin evidencia comparable, NO_GO para afirmar beneficio o invertir en ampliar VDC. No transformar ausencia de evidencia en éxito. No prometer que el usuario ahorre dinero con hardware voluntario; consumo eléctrico, CI y revisión tienen coste.

## Progreso y FODA

Histórico: 17/21 (81,0 %), W4 3/4, W5 0/3. Entrega especializada: **3/3**, con CP1-A, CP1-B y CP2 verificados. CP3-A verificada y CP3-B/C bloqueadas. W4.T4 conserva el estado NEEDS_CHANGES para su alcance original, W5.T1 sigue pendiente de certificación y A03 queda diferida.

FODA: F: adaptador y control de confianza ya implementados, reutilización de AI Horde y CI; D: ausencia de interfaz de consumo, receta sintética y acreditación real; O: mantenimiento distribuido y aportes a proyectos públicos, integración futura con orquestadores sin reemplazarlos; A: solapamiento funcional, escasez de workers adecuados, coste de verificación superior al ahorro, sobreingeniería. Confianza de completar esta replanificación documental 96 % estimada por inventario exacto y contratos disponibles.

**GO para entrega funcional especializada CP1–CP2 con gates acotados. NO_GO para ampliar orquestación generalista, activar sin CP3 o afirmar business value comercial demostrado.** Sin cambios de código ni ejecución de inferencia en esta replanificación.

## Evidencia del issue #3

- **CP1-A implementada.** La admisión conserva `ExpectedResult` exacto. Para la receta Go, el almacén reserva una sola solicitud por candidato antes de ejecutar, conserva el run y su primer intento y verifica la reserva al publicar. Las regresiones focales cubren reapertura, digest, base, efecto, tests protegidos y rechazo de informe fuera de identidad o ventana.
- **CP1-B implementada.** `vdc-batch` reutiliza eventos, snapshots, perfiles y despacho. La prueba local demuestra dos solicitudes nativas en curso, recuperación con el mismo cuerpo y clave de operación, y rechazo sin acreditación. El README registra los comandos de uso y el contrato JSON.
- **CP2 PASS.** Dos tareas nativas permanecieron en curso a la vez. Tras un envío incierto se recuperó la misma solicitud. El CI hospedado ejecutó la receta Go aislada dos veces, atestó los informes y publicó dos resultados independientes con los bytes y digests exactos. La aceptación rechazó el envío sin perfil, el resultado tardío y el informe alterado. El consumidor comprobó el SHA de base antes de integrar. [Run y artefactos](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48059832784).
- **Revisión independiente completada.** Identificó que el workflow debía recibir un candidato público reservado fuera de CI. Se incorporó el traspaso acotado al mismo workflow. Se reservó el run exacto en el almacén original, se transfirió el parche público de prueba y el informe atestado se verificó y publicó en ese almacén. Se cotejaron los bytes y SHA-256 del parche y del informe exportados. [Cambio](https://github.com/krukmat/virtual-ai-datacenter/commit/3c559fc) · [Run y atestación](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48094830320).

Confianza de ejecución tras contrastar contratos y entorno: 92 % en CP1-A por las transacciones y la verificación de identidad existentes, 91 % en CP1-B por las pruebas de recuperación de transporte y 89 % en CP2 por reutilizar el workflow atestado y haber demostrado el recorrido local. La entrega acotada queda congelada después de los dos runs.

## Aceptación funcional externa de CP2 (2026-12-08)

Validación de dos parches independientes para `internal/plans/graph.go` sobre `33f9a2fa1a0ce5a37018ba1456b35408fe23e0fb`. Ambos compilaron con `go build ./internal/plans`. El fixture existente preparó cada candidato en un almacén independiente, con una sustitución temporal del parche propuesto. El workflow de la base ejecutó la receta aislada con las pruebas protegidas.

| Candidato | Prueba existente `TestGraphOrdersAndFindsDependents` | CI hospedado | Resultado en el almacén |
| --- | --- | --- | --- |
| Correcto. Conserva el orden topológico al actualizar el grado de entrada. | PASS | [PASS y atestación](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48100478739) · [Informe exacto](evidence/graph-acceptance/pass-report.json) | ACEPTADA. El parche y el informe exportados coinciden byte a byte con los originales. [Publicación](evidence/graph-acceptance/publication.json) |
| Incorrecto. Invierte el orden topológico y devuelve dependientes antes de sus dependencias. | FAIL en la aserción de orden de `graph_test.go:33` | [FAIL_CANDIDATE y atestación](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48100679105) · [Informe exacto](evidence/graph-acceptance/fail-report.json) | VALIDANDO. El publicador rechazó el informe autenticado y la exportación carece de publicación, parche e informe. [Resultado](evidence/graph-acceptance/rejected-publication.json) |

Ambos informes se verificaron con `gh attestation verify` contra el workflow `isolated-validation.yml`, la referencia `refs/heads/main`, el SHA de base y el runner hospedado. Cada informe identifica la etiqueta pública `vdc-validation-<run_id>` por el ID de su ejecución. Confianza de ejecución ratificada del 95 %.

**CP2 funcional aceptada. Desarrollo congelado.** Los parches se evaluaron fuera de `main`. El código productivo, las pruebas y el workflow de `main` conservan los bytes de la base.

## Aceptación de CP3-A (2026-12-08)

**Ficha del [issue #3](https://github.com/krukmat/virtual-ai-datacenter/issues/3).** Clase `code`, tarea grande por verificación y publicación. Cierre observable con rechazo previo al transporte, recuperación exacta, control de publicación y evidencias en `main`. Estimación provisional de 2,60 millones de tokens medidos y 55 llamadas, con límite de 5,20 millones. Previsión de 3–6 puntos en 5 h y 0–1 semanal basada en los cambios de código comparables del checkpoint. Saldo inicial del 85 % en 5 h y 22 % semanal. Se partió de `af99fd2` con Go 1.26.5. La principal incertidumbre era el acoplamiento del modelo, los workers y el snapshot a la recuperación. Se verificaron los contratos del registro, el adaptador y la receta antes de ejecutar.

- **Registro y selección.** `TestMaintenanceBatch` despachó una tarea bajo un registro compatible y otra con un perfil acreditado histórico. Eligió el primer nombre elegible pese al orden de entrada y descartó un modelo sin esquema estricto. Cotejó el modelo y el perfil persistidos, recuperó el envío incierto con los mismos bytes y clave de operación y dejó ambas tareas en validación. La tarea sin autorización no se despachó.
- **Perímetro y vigencia.** Las regresiones de admisión bloquearon modelo incompatible, cuenta ajena, inputs sin autorización pública, cambios fuera de alcance, revocación y vencimiento antes del envío. Las regresiones de despacho conservaron los límites de replay, cuenta y expiración. Las de publicación rechazaron candidatos con un registro compatible revocado o vencido.
- **Validación independiente.** `TestGoValidationRequiresDurableExactReservation` ejercitó una tarea del alcance inicial con registro compatible. Rechazó la publicación sin reserva y los informes fuera del run o de la ventana reservados. Publicó una sola vez y reabrió el almacén con los bytes y digests exactos. La verificación de atestación usó el fixture local del límite de CI. Las evidencias de CI hospedado siguen en la aceptación de CP2. El workflow permanece intacto.

Regresiones locales aprobadas con `GOTOOLCHAIN=local` y `GOPROXY=off`, sin credenciales ni transporte real.

```sh
go build ./...
go vet ./...
go test -count=1 -v ./cmd/vdc-batch -run '^(TestMaintenanceBatch|TestBatchResumeRequiresCurrentManifest)$'
go test -count=1 ./internal/profiles ./internal/store ./internal/horde ./internal/validation -run 'Test(Active|Revocation|Registry|DeclaredCapability|Profile|Admission|Dispatch|Staging|Publication|CompatibilityApproval|GoValidation|GoRecipe|CheckReport|Attestation|PassRequires|NativeChat|SubmitRecovers|RejectMismatched|PrepareRejects|StatusRequires)'
git diff --check
```

**CP3-A PASS. Desarrollo congelado.** El siguiente gate operativo es CP3-B, a cargo de ChatGPT y el operador, con evidencia de un perímetro y una capacidad compatibles y autorización expresa de activación.
