# Roadmap de implementación

8 de diciembre de 2026 · Base de ejecución `158f7aedbca6e1e96213028a1f29433862a88570` en `main`. [Alcance y gate de activación aprobados](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md).

**NO_GO operativo.** La ejecución usa contratos estáticos y pruebas ordinarias locales. La activación exige un proyecto y una clase concretos, perfil acreditado, instancia y pool autorizados, límites y ociosidad verificables, credenciales acotadas, CI aislado, receta e identidad de informes, presupuesto, plazo y autorización expresa.

## DAG recalculado

Las flechas de dependencia de la tabla requieren que el predecesor pase su gate. El identificador de tarea se conserva en el plan. La separación permite comprobar piezas puras antes de fijar sus consumidores.

| Nodo | Predecesores directos | Criterio de aceptación |
| --- | --- | --- |
| W2.T3-A · Contrato y registro de perfiles | W2.T2 | Identidad revisionada, procedencia de observaciones, aprobación y evidencia separadas de declaraciones, vigencia y revocación verificadas localmente. |
| W3.T1-A · Diseño de persistencia | W1.T3, W2.T1 | Contrato de transacción, mecanismo, soporte y pruebas de recuperación definidos. |
| W4.T1-A · Prevalidación de propuestas | W1.T4, W2.T2 | Límites, base identificada, SHA-256 de los bytes y ámbito de las rutas declaradas, todo sin E/S. |
| W2.T4 · Compatibilidad estática | W2.T2, W2.T3-A | Contrato fijo del adaptador comprobado con respuestas controladas y perfil de prueba. Gates de instancia real documentados. |
| W3.T1-B1 · Confirmación local | W3.T1-A | Exclusión entre procesos, integridad, confirmación y recuperación probadas sobre filesystem local. |
| W3.T1-B2 · Eventos y revisiones | W3.T1-B1 | Identidad, deduplicación, vigencia e historial sobre el mecanismo comprobado. |
| W3.T1-B3 · Concesiones | W3.T1-B2, W2.T2, W2.T3-A | Unicidad, generación, correlación, caducidad e invalidación transaccionales. |
| W3.T2-A · Grafo de revisiones | W1.T3, W2.T1 | Identidad y aristas versionadas, detección de ciclos y cálculo determinista de dependientes. |
| W2.T3-B · Registro durable | W2.T3-A, W3.T1-B3 | Perfiles y revocaciones sobreviven a reinicio y pueden comprobarse en la transacción de concesión. |
| W3.T2-B · Snapshots e invalidación | W3.T1-B3, W3.T2-A | Fijar bytes y salidas aceptadas, deduplicar e invalidar revisiones dependientes en la versión de plan correcta. |
| W3.T3 · Admisión | W2.T3-B, W3.T2-B | Reglas de clase, perfil, perímetro, contexto, plazo y presupuesto. Los rechazos producen cero envíos. |
| W3.T4 · Despacho y recuperación | W2.T4, W3.T3 | Reconciliar bajo concesión y retención comprobables. Carreras y resultados tardíos quedan excluidos en pruebas locales. |
| W4.T1-B · Staging | W4.T1-A, W3.T4 | Referencia inmutable al candidato identificado y vigente, con límites y perímetro de almacenamiento. |
| W4.T2 · Validación CI | W4.T1-B, CI y receta del proyecto | Identidad y atestación comprobables, receta fijada y aislamiento efectivo antes de ejecutar código. |
| W4.T3-A · Publicación durable | W4.T1-B, contrato común W4.T3 | Vigencia, unicidad, idempotencia e invalidación bajo la misma transacción del almacén. |
| W4.T3-B · Evidencia autenticada y composición | W4.T2, contrato común W4.T3 | Vinculación de la solicitud, los bytes exactos y el commit compuesto. |
| W4.T3 · Gate integrado | W4.T3-A, W4.T3-B | Publicación y consumo del conjunto vigente con evidencia autenticada. |
| W4.T4 · Auditoría | W4.T3 | Seguridad, contratos y trazabilidad contrastados con evidencia de implementación. |
| W5.T1 · Certificación funcional | W4.T4, entorno autorizado | Flujo integrado con evidencia de seguridad, recuperación y aceptación. |
| W5.T2 · Activación | W5.T1, perfil, instancia, pool, CI y autorización | Evidencia operativa de todos los gates. |
| W5.T3 · Evaluación operativa | W5.T2, datos de trabajo ordinario autorizado | Calidad, plazo y coste por cambio integrado. |

La oleada inicial ocupa las tres líneas solicitadas. El grafo puro W3.T2-A queda en la siguiente oleada por capacidad de revisión e integración. W3.T1-A solo consume contratos de diseño. W4.T1-A trabaja con tipos existentes y deja la comprobación de efectos Git para CI. W3.T1-B3 y W2.T4 son consumidores del contrato W2.T3-A. El primero persiste la referencia de perfil y el segundo verifica el adaptador con datos controlados. La transacción de admisión sí exige el registro durable. Así se elimina la dependencia de orden entre W2 completo y la base de persistencia, manteniendo el cierre de cada gate funcional.

## Oleadas y propiedad

| Oleada | Líneas listas al cumplir predecesores | Gate de salida |
| --- | --- | --- |
| 1 | W2.T3-A · W3.T1-A · W4.T1-A | Pruebas de perfiles y artefactos, comprobación del diseño contra W1 y suite local. |
| 2 | W2.T4 · W3.T1-B1 · W3.T2-A | Certificación de transporte, recuperación del archivo y pruebas del grafo. |
| 3 | W3.T1-B2 | Eventos y revisiones coherentes después de reabrir el estado. |
| 4 | W3.T1-B3 | Concesión, presupuesto, caducidad e historial en la misma transacción. |
| 5 | W2.T3-B · W3.T2-B | Integración de perfiles y snapshots antes de comenzar admisión. |
| 6 | W3.T3 | Filtros en la versión vigente del plan, con rechazos antes del transporte. |
| 7 | W3.T4 | Recuperación y exclusión de resultados vencidos con transporte controlado. |
| 8 | W4.T1-B | Staging y comprobación de referencia, ámbito y vigencia. |
| 9 | W4.T2 | Identidad, aislamiento y evidencia certificada con fixtures sintéticos. |
| 10 | W4.T3-A y W4.T3-B en paralelo tras fijar el contrato común | Integración serial del almacén, gate conjunto y entrega de evidencia. |
| 11–14 | W4.T4 → W5.T1 → W5.T2 → W5.T3 | Auditoría independiente y gates posteriores de certificación, activación y evaluación. |

En la oleada 1, perfiles tiene `internal/profiles/`, persistencia tiene su documento de diseño y artefactos tiene `internal/artifacts/`. Integración es titular de `internal/contracts/patch.go`, `internal/horde/proposal.go`, README y este roadmap. La primera oleada fijó referencias explícitas de perfil, vigencia y revocación sin selección implícita, SHA-256 y bytes exactos, base Git inmutable, allowlist de rutas exactas y protección de subárbol por segmentos. La comprobación léxica de rutas se comparte sin alterar la interpretación del adaptador. La integración central revisa contratos y archivos, ejecuta las pruebas y publica en `main` sin ramas auxiliares.

El paralelismo inicial compensa porque las tres líneas tienen entradas fijas y editan archivos disjuntos. Los agentes parten de encargos acotados, hacen pruebas focalizadas y entregan a una única verificación integrada. Las dos líneas propuestas para la oleada 5 requieren asignar por separado las operaciones de perfiles y snapshots antes de editar el almacén. Cualquier cambio de esquema común se integra de forma serial. El umbral para abrir cada subtarea es una estimación de ejecución **estrictamente superior al 85 %**, con evidencia previa verificable. NE bloquea la ejecución hasta replantear o probar el supuesto de mayor riesgo. Las pruebas aprobadas se contabilizan como evidencia de aceptación, frente a la estimación previa que abre el trabajo.

En la oleada 2, persistencia tiene `internal/store/`, grafo tiene `internal/plans/` e integración conserva `internal/horde/compatibility_test.go`, la certificación y el roadmap. El contrato físico es privado, con un único escritor por directorio y confirmación de estado íntegro antes de efectos. El grafo recibe un conjunto cerrado de revisiones de un proyecto, usa aristas por revisión y ordena primero las dependencias. El orden, las consultas transitivas y el conflicto de contención son deterministas.

## Evidencia y progreso

Proyecto base `████████░░░░░░░░░░░░░ 8/21` tareas originales cerradas. Cada tarea original cuenta una vez cuando pasan todas sus partes. Las barras por oleada cuentan líneas con gate pasado. Una barra parcial de tarea cuenta entregables comprobados, sin estimar horas por completar. La activación tiene gate propio.

| Oleada 1 · Subtarea | Confianza previa y fundamento | Evidencia verificable |
| --- | --- | --- |
| W2.T3-A | 95 %. Política versionada, tipos de manifiesto disponibles y evaluación local por referencia y tiempo. | `go test -count=1 ./internal/profiles`. Identidad exacta, vigencia, revocación, evidencia y copia independiente. |
| W3.T1-A | 93 %. Reglas de concesión fijadas y primitivas de Go verificadas en la distribución instalada. | Revisión de invariantes, orden de confirmación, recuperación y límites de soporte. [Diseño transaccional](W3-T1-TRANSACTIONAL-PERSISTENCE.md) |
| W4.T1-A | 94 %. `PatchProposal`, `GitBase` y `ChangeScope` versionados, predicado de rutas disponible y validación determinista. | `go test -count=1 ./internal/artifacts`. Límites de bytes y archivos, hash exacto, rutas y base. |

Oleada 1 `███ 3/3` · W2.T3 `█░ 1/2` · W3.T1 `█░░░ 1/4` · W4.T1 `█░ 1/2`. La suite `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 ./...` pasó en los cuatro paquetes con Go 1.26.5 en Darwin ARM64. También pasaron `go build ./...`, `go vet ./...`, `go mod tidy -diff`, formato y revisión de espacios. `go list -m all` mostró solo el módulo local. El proyecto queda en `████████░░░░░░░░░░░░░ 8/21` tareas originales cerradas.

La revisión de integración separó W3.T1-B1 de W3.T1-B2. La aceptación del filesystem precede al diseño de los cambios de estado que dependen de él. El host verificable para la siguiente oleada es Darwin ARM64 con APFS local. Acreditar Linux en ejecución o durabilidad ante pérdida de energía requiere evidencia propia.

| Oleada 2 · Subtarea | Confianza previa y fundamento | Evidencia verificable |
| --- | --- | --- |
| W2.T4 | 95 %. Referencia upstream fijada, fixture de contrato existente y tipos compatibles con límites y allowlist explícitos. | `TestProfileRequestCompatibility` y suite Horde. [Certificación estática](W2-T4-HORDE-COMPATIBILITY.md) |
| W3.T1-B1 | 94 % en Darwin/APFS local. Volumen APFS de pruebas confirmado con `df` y `mount`, primitivas inspeccionadas en Go 1.26.5 y pruebas multiproceso con `os/exec`. | Pruebas focales del archivo y recuperación. [Diseño y límites](W3-T1-TRANSACTIONAL-PERSISTENCE.md) |
| W3.T2-A | 94 %. Identidades tipadas y algoritmo acotado a aristas versionadas sin almacenamiento. | `go test -count=1 ./internal/plans`. Orden topológico, invalidación transitiva, ciclos, referencias ausentes y copias. |

Oleada 2 `███ 3/3` · W2.T4 `█ 1/1` · W3.T1 `██░░ 2/4` · W3.T2 `█░ 1/2` · Proyecto `█████████░░░░░░░░░░░░ 9/21`. El mecanismo físico pasó pruebas locales de contención y caída en dos procesos, reapertura, integridad, estado ausente y confirmación del directorio. La suite `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 -timeout=90s ./...` pasó en los seis paquetes. Pasaron `go build`, `go vet`, formato, comprobaciones Git, módulos y compilación cruzada para Linux y Windows AMD64. Solo se ejecutaron pruebas del almacén en APFS local, Darwin ARM64.

La integración fijó un error de contención no bloqueante y un marcador exclusivo de inicialización. Se abre primero el gate de identidad e historia para eventos y revisiones (W3.T1-B2). La transición de concesión (W3.T1-B3) consumirá ese estado y necesita su propia verificación de generación, snapshot, límites y correlación.

Oleada 3 `█ 1/1` · W3.T1 `███░ 3/4` · Proyecto `█████████░░░░░░░░░░░░ 9/21`. W3.T1-B2 abrió con 93 % por el mecanismo APFS demostrado y las identidades de evento y revisión fijadas en W1. El almacén conserva la identidad del lote, la huella de entrada, el manifiesto y la auditoría en una transacción. Las pruebas verifican reinicio, replays, conflictos, obsolescencia, copia independiente, contención y fallo cerrado. La integración comprobó que las identidades rechazadas o aceptadas por el almacén se puedan representar en el grafo. Pasaron `go test -race -count=1 -timeout=90s ./...`, `go build`, `go vet`, formato y módulos. [Registros y pruebas](../../internal/store/records_test.go)

W3.T1-B2 tuvo una sola línea de escritura en `internal/store/`. La siguiente integración de dominio compartirá ese límite para evitar dos cambios simultáneos de esquema.

## Punto de reanudación

La oleada 3 se publicó en `3902013` y el corte anterior en `045d1a4`. Se comprobó que los 19 nodos de subtareas y sus dependencias forman un DAG de 14 oleadas de hasta tres líneas con sus gates externos. Tras la oleada 3, W3.T1-B3 es el único nodo listo para reevaluación por dependencia. Los cambios de perfiles y snapshots comparten el estado posterior a ese gate. [Diseño de persistencia](W3-T1-TRANSACTIONAL-PERSISTENCE.md)

**NO_GO de ejecución de W3.T1-B3 en este tramo por presupuesto.** En el gate había 36 % restante de 5 h (reinicio 04:14) y 41 % semanal (10 de diciembre, 08:38), hora de Madrid. La oleada 3 consumió ocho puntos de la ventana de 5 h y dos de la semanal observados en el trabajo de este repositorio. La siguiente incluye más transiciones de estado, correlación y pruebas de carreras. La previsión conservadora de hasta 16 y cuatro puntos respectivamente alcanzaría el límite de 20 % restante en la ventana corta. El uso de la cuenta es compartido.

La próxima verificación debe fijar la identidad de la concesión, el límite de bytes que deja margen para confirmar su cierre y la vinculación al cuerpo preparado. El gate requiere una sola reserva bajo contención, generación que nunca retrocede, correlación con los mismos bytes, y exclusión de resultados vencidos, cancelados u obsoletos. Se probará sobre el almacén publicado con fixtures locales. La activación sigue bajo el gate de W1.T5.

## FODA

| Fortalezas | Oportunidades | Debilidades | Amenazas |
| --- | --- | --- | --- |
| Contratos versionados, API nativa fijada, compilador y pruebas locales con la biblioteca estándar. | Adelantar verificaciones deterministas con propiedad exclusiva y reutilizar el CI consumidor cuando exista. | Perfil, instancia, entorno de almacenamiento de producción y CI aún sin evidencia operativa. | Revisiones obsoletas, deriva de upstream, carreras, semántica del filesystem e interpretación diferente de rutas en checkout. |

## Revisión de reanudación — ChatGPT, 2026-12-08

Base `cf0ec363`. Se verificó el contrato de B3 contra `internal/store`, `internal/horde` e `internal/profiles`. El detalle de operaciones, margen de cierre, transición de revisión, correlación y pruebas de aceptación está consolidado en [W3.T1-B3](W3-T1-TRANSACTIONAL-PERSISTENCE.md#w3t1-b3--contrato-de-concesión-listo-para-implementación-revisión-2026-12-08). Es un refinamiento documental del gate ya existente, no una tarea nueva ni una modificación de arquitectura.

**Bloqueo de ejecución en el entorno ChatGPT:** Go 1.23.2 Linux disponible frente a Go 1.26 requerido; la descarga de Go 1.26.5 y el acceso directo al checkout por Git fallaron por falta de conectividad DNS. El conector permite leer y publicar documentos, pero no ejecutar el toolchain remoto. No se introducen nuevos runners, servicios ni dependencias. Se completó la revisión documental con confianza estimada 92%; no se ha abierto la implementación B3 al no poder justificar confianza >85% para su entrega verificada. El saldo de Codex de la revisión anterior no se considera saldo actual. No se han ejecutado pruebas ni inferencias nuevas.

Progreso verificable: W3.T1-B3 gate funcional 0/1; W3.T1 3/4; oleada 4 0/1; proyecto 9/21 tareas originales cerradas (42,9%); implementación 3/15 (20%). El contrato de detalle queda listo, sin contar como cierre de un nodo. Se conserva el único punto de reanudación W3.T1-B3 y las dependencias de oleada 5. **NO_GO de implementación en este entorno y de activación operativa; GO del diseño de detalle.**

## Resultado de la oleada 4 — W3.T1-B3

Oleada 4 `█ 1/1` · W3.T1 `████ 4/4` · Proyecto `██████████░░░░░░░░░░░ 10/21`. Base `852562e`, Go 1.26.5, Darwin ARM64 y APFS local. [Pruebas de concesiones](../../internal/store/leases_test.go)

| Parte | Confianza previa | Evidencia del gate |
| --- | --- | --- |
| Reserva y correlación | 95 % | Dos procesos dejan una sola reserva. Reinicio, cuerpo exacto, referencia de perfil, cuenta, generación, receipt idempotente y conflictos de clave y UUID. |
| Vigencia e invalidación | 93 % | Deadline, vencimiento inclusivo, cancelación, sustitución y exclusión de receipts y cierres tardíos. El retiro conserva la correlación y los débitos anteriores. |
| Margen de cierre | 90 % | Estado cercano a 64 MiB. Nuevas escrituras se rechazan por capacidad y la vinculación y el retiro reservado se confirman. |
| Gate integrado | 92 % | Fallos antes de Rename y en fsync posterior, reconciliación por la identidad original y regresión con detector de carreras. |

Pasaron `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 -timeout=90s ./...`, build, vet, formato, módulos y comprobaciones de Git. La compilación cruzada pasó en Linux y Windows AMD64. La evidencia de ejecución del almacén corresponde a APFS local.

La reserva fija el coste mediante los topes de salida y kudos de la preparación Horde. Cada intento consume también una unidad del máximo de intentos de la revisión. El límite de crédito de esta ruta usa la unidad `kudos`. El cierre conserva el débito completo. Una revisión LISTA necesita una referencia de snapshot y perfil y el destino y workers fijados internamente. La validación de la pertenencia y la vigencia del perfil sigue en admisión. La comprobación de vigencia confirma el estado local bajo el bloqueo y los consumidores controlarán el plazo para los efectos remotos.

La oleada 5 tiene dos líneas elegibles, W2.T3-B y W3.T2-B. El registro durable reutilizará la comprobación por referencia de `profiles.Registry`. Snapshots reutilizará el grafo puro y la invalidación local de concesiones. Las operaciones de cada línea pueden desarrollarse con archivos disjuntos cuando haya presupuesto. Los cambios al esquema y a la validación del almacén se integrarán en serie. **NO_GO operativo.**

## Resultado de la oleada 5 — perfiles y snapshots

Oleada 5 `██ 2/2` · Proyecto `████████████░░░░░░░░░ 12/21`. Base `fc06d289`, Go 1.26.5, Darwin ARM64 y APFS local.

| Línea | Confianza previa | Evidencia del gate |
| --- | --- | --- |
| W2.T3-B | 91 % | Aprobación por proyecto y revisión exacta, alta antes del primer evento, reapertura, conflicto, copia independiente y revocación en su instante efectivo. [Pruebas del registro](../../internal/store/profile_registry_test.go) |
| W3.T2-B | 90 % | Reapertura, copia de mensajes e inputs, salidas aceptadas con contrato fijado, deduplicación, exclusión por plan e invalidación transitiva con retiro de concesiones. [Pruebas de snapshots](../../internal/store/snapshots_test.go) |

Los dos registros se leen dentro de la misma transacción después de reabrir el almacén. Pasaron `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 -timeout=90s ./...`, build, vet, verificación de módulos, formato y comprobaciones de Git.

W3.T3 queda elegible. Su transacción debe comprobar el vínculo del perfil acreditado, el snapshot de la versión del plan y el cuerpo exacto de la solicitud preparada, con cero envíos ante un rechazo. **NO_GO operativo.**

## Resultado de la oleada 6 — admisión

Oleada 6 `█ 1/1` · Proyecto `█████████████░░░░░░░░ 13/21`. Base `6a6bc64`, confianza previa 91 %.

La reserva comprueba bajo un solo bloqueo la revisión y las dependencias vigentes, el perfil exacto aprobado para el proyecto, la variante y los mensajes de la solicitud preparada. Fija el cuerpo, el destino, el perfil y el snapshot antes de autorizar efectos. La evidencia de entrada del coordinador identifica el snapshot, la variante, el cálculo de contexto y los límites del pool y la cuenta. Las etiquetas de impacto y dificultad se cotejan por igualdad porque el contrato no define un orden entre ellas. La ruta Horde admite `patch_proposal` y procedencia `horde_reported`.

El gate verificó el enlace tras reabrir el almacén, la exclusión de solicitudes con mensajes sustituidos, perfil revocado, plan incorrecto y perímetro ajeno, y los límites de contexto, plazo y crédito. Los rechazos conservan la causa y producen cero intentos y llamadas al transporte. Pasaron `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 -timeout=90s ./...`, build, vet, módulos, formato y comprobaciones de Git. [Pruebas de admisión](../../internal/store/admission_test.go)

W3.T4 queda elegible con transporte controlado. **NO_GO operativo.**

## Resultado de la oleada 7 — despacho y recuperación

Oleada 7 `█ 1/1` · Proyecto `██████████████░░░░░░░ 14/21`. Base `b654bb5`, confianza previa 90 %.

El coordinador confirma durabilidad y comprueba la concesión, el snapshot y el perfil antes de cada intercambio acotado. Con un envío ambiguo, la reapertura recupera la misma cuenta, instancia, clave y cuerpo dentro de la retención. Una vez confirmada la correlación, el coordinador consulta ese ID. La cancelación confirma el retiro local antes del DELETE.

Las pruebas controladas cubren reapertura, error de sincronización al confirmar el recibo, vencimiento de retención y concesión, revocación, cuenta incorrecta, concurrencia, desaparición del ID y exclusión de resultados tardíos. Pasaron `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 -timeout=90s ./...`, build, vet, módulos, formato y comprobaciones de Git. [Pruebas de despacho](../../internal/store/dispatch_test.go)

W4.T1-B queda elegible para preservar el candidato observado. **NO_GO operativo.**

## Resultado de la oleada 8 — staging

Oleada 8 `█ 1/1` · Proyecto `███████████████░░░░░░ 15/21`. Base `2c3f28b`, confianza previa 93 %.

El staging coteja correlación nativa, generación, perfil, snapshot, base, plazo y ámbito. En una transacción fija el diff UTF-8 y su referencia por digest en el almacén privado, completa la concesión y deja la revisión en `VALIDANDO`. Un duplicado idéntico recupera la referencia existente. La sustitución conserva la evidencia histórica.

El gate verificó reapertura y rechazo de bytes modificados, duplicado conflictivo, rutas fuera de ámbito, vencimiento, cancelación, sustitución y revocación. Pasaron `GOTOOLCHAIN=local GOPROXY=off go test -race -count=1 -timeout=90s ./...`, build, vet, módulos, formato y comprobaciones de Git. [Pruebas de staging](../../internal/store/staging_test.go)

## Resultado de W4.T2 — validación aislada

W4.T2 `████████ 8/8` grupos sintéticos verificados · Proyecto `████████████████░░░░░ 16/21`. Base `479369b`, ejecución CI en `29f645f`.

GitHub Actions ejecutó la receta fijada en Docker restringido dentro de una VM hospedada. Otra VM atestó los informes. La verificación externa autenticó el commit, la ejecución, el intento y la evidencia de los ocho grupos. **GO para certificación sintética. NO_GO operativo.** W4.T3 conserva la publicación transaccional y el gate de composición. [Evidencia, reproducción y FODA](W4-T2-ISOLATED-VALIDATION.md)

## Resultado de W4.T3 — publicación y composición

W4.T3 `████ 4/4` · Proyecto `█████████████████░░░░ 17/21`. Base `6566949`. Gate integrado PASS en Go 1.26.5/APFS y revalidación `████████ 8/8` de la evidencia firmada de W4.T2.

El almacén confirma una sola referencia por revisión vigente y guarda los informes autenticados y su decisión. El gate conjunto exige el PASS de la solicitud aprobada y coteja cada publicación actual bajo el mismo estado del almacén. W4.T4 queda elegible para la auditoría independiente asignada a ChatGPT. W5.T1 sigue condicionado al resultado de la auditoría y al entorno autorizado. **NO_GO operativo.** [Evidencia, reproducción y FODA](W4-T3-TRANSACTIONAL-PUBLICATION.md)

## Resultado de W4.T4 — auditoría independiente

Auditoría estática completada; **NEEDS_CHANGES**, cierre 0/1 y correcciones 0/3. Proyecto 17/21, W4 3/4. [Informe de auditoría](W4-T4-INDEPENDENT-AUDIT.md). A01 incompatibilidad entre ExpectedResult y la receta certificada; A02 reserva y correlación de validación antes del efecto CI; A03 derivación del árbol compuesto y PASS atestado del nuevo contrato. Reapertura focal de W4.T4 con Codex para correcciones y ChatGPT para cierre independiente. No se amplía el alcance. W5.T1 bloqueada hasta superar el gate. **NO_GO operativo.**

## Replanificación orientada a utilidad — 2026-12-08 (HISTÓRICA, SIN VIGENCIA)

Se modifica la secuencia de trabajo restante, no los resultados históricos ni la política de seguridad. Prioridad: un consumidor de desarrollo de software capaz de utilizar VDC para entregar cambios verificables, con ventaja potencial frente a Codex/Claude directos o AI Horde sin coordinación. No desarrollar mecanismos genéricos sin necesidad identificada. La auditoría W4.T4 sigue abierta; sus hallazgos no se declaran resueltos ni se da por certificado el alcance original.

| Entrega | Responsable | Dependencia y aceptación |
| --- | --- | --- |
| R1 — Caso de uso y elegibilidad | Codex, revisión ChatGPT | Identificar un cambio ordinario pendiente, público/autorizado, de un proyecto existente (VDC es candidato por su repositorio público, no una selección definitiva). Fijar clase, base, criterios, flujo actual de referencia, presupuesto y evidencia previa de perfil/worker/CI. Sin nuevos benchmarks ni inferencia. Si no existe caso con valor diferencial plausible o perfil elegible, detener inversión y emitir NO_GO justificado. Confianza de revisión documental preliminar 95 %, no de elegibilidad del modelo. |
| R2 — Flujo funcional mínimo (W4.T4 / W5.T1 acotadas) | Codex, auditoría ChatGPT | R1 con caso útil; una invocación reproducible del flujo manifiesto → admisión → adaptador → staging → CI → informe auténtico → publicación. Reutilizar APIs y fixtures ordinarios; transporte Horde controlado, sin inferencia real. Integrar A01. Para A02, una única solicitud de validación durable, aprobada y debitada antes del CI manual; vincular ejecución exacta, sin reintentos automáticos; fallo o incertidumbre bloquean. A03: un parche por unidad de integración; el proyecto conserva autoridad de merge, cotejo del diff exacto y su CI de integración; no declarar certificado el mecanismo multiparche ni autorizarlo. Verificar de forma integrada el éxito, rechazo y recuperación mínimos existentes; sin otra auditoría general. Confianza de implementación NE hasta R1 y comprobación del entorno; no abrir subtareas <=85 %. |
| R3 — Decisión de activación y valor (W5.T2–T3) | ChatGPT + Codex | R2 aprobado, perfil real previamente acreditado, pool/ociosidad y perímetro autorizados, receta real y presupuesto. Mantener autorización expresa de activación. Solo trabajo ordinario autorizado, no piloto; coste por cambio integrado y plazo comparables a la alternativa existente, incluidos CI/revisión/retrabajo. Si faltan evidencia o ventaja, NO_GO y archivar sin más desarrollo. |

A02 no se elimina como garantía: se reduce a una única reserva y ejecución manual. A03 se difiere para el alcance multiparche; la certificación original W4.T4/W5.T1 no se declara PASS mientras no se cubra su alcance o se apruebe formalmente un alcance reducido. No se elimina el gate de composición para múltiples candidatos. El primer paso R1 no autoriza tráfico real, cambios arquitectónicos, infraestructura, pilotos ni benchmarks. No repetir W4.T2 ni crear nuevos servicios. El trabajo futuro utiliza una sola línea de entrega y paralelismo únicamente donde ahorre trabajo verificablemente.

FODA: F: adaptador, almacén y CI existentes reutilizables; D: utilidad y elegibilidad de perfiles no acreditadas; O: evitar inversión innecesaria y resolver un cambio ordinario con menor esfuerzo total; A: sobreingeniería, retrabajo y disponibilidad de workers insuficiente. GO para replanificación y revisión de valor; NO_GO para activación o desarrollo adicional sin caso útil y confianza >85 %. Progreso histórico sin cambio: 17/21 (81,0 %), W4 3/4. R1–R3 no se contabilizan como tareas adicionales ni como cierres. Issue #3 se actualiza al nuevo orden.

## Resultado de R1 — NO_GO (HISTÓRICO, DECISIÓN SUPERADA)

8 de diciembre de 2026 · Base VDC `b59e13070b96712d7fae889517f44989150895f1` · [Encargo](https://github.com/krukmat/virtual-ai-datacenter/issues/3).

**Decisión.** Detener la inversión y archivar el tramo R2–R3. El backlog vigente de VDC solo ofrece correcciones de su propio flujo de validación. En el cambio más acotado, producir una propuesta fuera del equipo del mantenedor no elimina ninguna verificación ni aporta un ahorro plausible que justifique operar el flujo. Además, faltan perfil acreditado, capacidad autorizada y CI elegible para el cambio.

**Cambio contrastado.** A01 es un defecto público y pendiente de VDC, de la clase parche local Go con regresión determinista. Admisión trata `ExpectedResult` como un identificador y rechaza `"answer\n"` y `"baseline\n"`, que exige la receta certificada. La aceptación exige que `AdmitAndReserve` admita `SyntheticChecks()` con sus bytes exactos y siga rechazando valores vacíos e identificadores inválidos. Es una corrección del flujo que se usaría para calificar la propuesta y es un prerrequisito de R2. Por ello, no sirve como entrega independiente de un consumidor de VDC. [Auditoría A01](W4-T4-INDEPENDENT-AUDIT.md#a01--incompatibilidad-de-valores-de-aceptación-defecto-estático-confirmado)

| Flujo para el mismo cambio y criterio | Trabajo hasta el cambio integrado |
| --- | --- |
| Asistencia directa, flujo de referencia | El mantenedor entrega el contexto local al asistente, revisa el diff y verifica la regresión focal y los tests del paquete antes de integrar. El repositorio ya ofrece pruebas locales sin servicios. [Desarrollo local](../../README.md#desarrollo-local) |
| AI Horde directo | Puede devolver el texto del diff. El mantenedor sigue preparando el contexto, cotejando la base y el diff, y realizando la misma validación y revisión. [Compatibilidad del adaptador](W2-T4-HORDE-COMPATIBILITY.md) |
| VDC sobre AI Horde | Reutilizaría el adaptador y la reserva ligada al snapshot. Staging y publicación conservarían el diff exacto con un informe autenticado. Esta trazabilidad sería diferencial si un consumidor integrara habitualmente parches de workers externos y evitara comprobaciones manuales de vigencia y correlación. Para A01, el mantenedor sigue revisando el mismo diff y ejecutando la misma regresión. Preparar el manifiesto y correlacionar el CI añade trabajo, y el defecto impide usar la receta ya certificada en esa ruta. [Publicación](W4-T3-TRANSACTIONAL-PUBLICATION.md) · [Auditoría](W4-T4-INDEPENDENT-AUDIT.md) |

El criterio económico es reducir el coste total por cambio integrado, a igual calidad y con un plazo compatible. Se cuentan preparación, inferencia, espera, CI, revisión, retrabajo y coordinación. En este cambio único no se identificó un paso del mantenedor que VDC evite ni una carga ordinaria recurrente que amortice su preparación. No hay tiempos ni costes comparables que permitan cuantificar un ahorro.

| Evidencia previa | Reutilización y elegibilidad |
| --- | --- |
| Perfil | Registro y admisión implementados. La política no identifica un perfil aprobado ni resultados previos equivalentes para esta clase. Los perfiles de prueba ejercitan el contrato. [Política de acreditación](W1-T2-MODEL-CAPABILITY-ACCREDITATION.md#arranque-sin-dependencia-circular) |
| Worker e instancia | El transporte controlado demuestra compatibilidad del adaptador. No hay evidencia aportada de una instancia y una allowlist autorizadas con capacidad ociosa efectiva para un perfil acreditado. [Evidencia de compatibilidad](W2-T4-HORDE-COMPATIBILITY.md) |
| CI | Hay pruebas Go locales y 8/8 grupos de CI atestados para parches sintéticos sobre un `main.go` efímero. Esa receta no ejecuta la regresión de `internal/store` ni valida un parche ordinario contra el repositorio. Falta una receta aislada elegible para este cambio y siguen abiertos los hallazgos de integración. [Certificación](W4-T2-ISOLATED-VALIDATION.md#evidencia-de-aceptación) · [Auditoría](W4-T4-INDEPENDENT-AUDIT.md#hallazgos-bloqueantes) |

Presupuesto de R1: revisión documental en esta sesión, 0 intentos de inferencia, 0 kudos y 0 ejecuciones adicionales de CI. Sin presupuesto operativo aprobado para el cambio. W4.T4 sigue en `NEEDS_CHANGES` y la activación en `NO_GO`. Solo corresponde reconsiderar la inversión si un consumidor aporta trabajo ordinario con ahorro plausible y evidencia previa de elegibilidad.

**Ficha R1.** Clase `research`, tarea pequeña. Cierre observable: decisión sustentada sobre un cambio vigente, comparación, presupuesto y evidencia previa, publicada en `main`. Estimación de 980 000 tokens acumulados y 19 llamadas, con tope de 1 960 000 tokens. Confianza documental del 95 % basada en la comprobación del roadmap y del alcance publicable. La incógnita principal era la elegibilidad operativa. Fuentes: replanificación, A01 y evidencia de acreditación, compatibilidad y CI enlazada arriba.

## Replanificación definitiva — finalización del framework (2026-12-08)

**Vigente. Sustituye R1–R3 y anula la decisión de archivar el proyecto derivada de R1.** Se conserva su evidencia documental como antecedente: la falta de acreditación de perfiles reales y de CI para un consumidor concreto bloquea activación, no desarrollo ni certificación funcional. R1 evaluó un cambio aislado de VDC frente a asistencia directa; no demuestra que la agregación de capacidad ociosa distribuida carezca de valor. No repetir esa evaluación. Se mantienen los contratos W1, la auditoría W4.T4 y el historial de 17/21 tareas cerradas.

Objetivo: completar un **framework de desarrollo de software distribuido** que aproveche capacidad ociosa heterogénea vía la API nativa de AI Horde, coordine tareas independientes y dependientes, asigne trabajo según perfiles acreditados y permita integrar resultados verificados. El valor diferencial es agregar capacidad, paralelizar trabajo, especializar modelos y complementar los flujos existentes; no superar frontier models. No se reimplementan workers, matching, colas ni gestión de ociosidad de Horde. El framework no se restringe a un equipo o plataforma.

### Única entrega de finalización funcional: W4.T4 + W5.T1

| Trabajo | Responsable | Aceptación y dependencia |
| --- | --- | --- |
| A01 | Codex | Resolver incompatibilidad de ExpectedResult y SyntheticChecks, preservar bytes exactos y probar admisión con receta real. Confianza preliminar 97 %. |
| A02 | Codex | Simplificar a una validación manual autorizada por candidato, con reserva durable previa al CI, correlación de run/intento, presupuesto y exclusión de duplicados. Sin servicio adicional ni reintentos automáticos; fallo o incertidumbre bloquean. Diseño 90 %, implementación NE hasta ratificación. |
| A03 | Codex | Conservar composición multiparche, cotejar bytes, digests y orden de candidatos contra el árbol de composición sin conflictos, obtener PASS auténtico conjunto y rechazo del caso negativo. Reutilizar CI y receta existentes. Conflictos/merge externos. Diseño 91 %, implementación NE hasta ratificación. |
| W5.T1 preparación | Codex | Preparar invocación reproducible del framework con las interfaces existentes mientras se corrigen las piezas independientes. No crear un producto consumidor, UI, servicio ni dependencias. Confianza NE hasta comprobar contratos y entorno. |
| W4.T4 cierre | ChatGPT | Una revisión focal de A01–A03 y sus evidencias; no reabrir auditorías ya cerradas sin defectos identificados. Gate previo a W5.T1. |
| W5.T1 aceptación | Codex + ChatGPT | Probar el flujo integrado ordinario: dos tareas independientes simultáneamente en curso, una dependiente que espera ambas salidas aceptadas, perfiles diferenciados de prueba cuando corresponda, recuperación, validación autenticada, publicación única y composición. Transporte controlado y CI sintético autorizado ya existente. Distinguir resultados de pruebas de capacidad/ociosidad reales. Documentar la invocación y el consumo de resultados. |

Un único encargo de implementación, dos gates consecutivos. Paralelizar piezas independientes con propiedad exclusiva y serializar cambios compartidos. No hacer otra evaluación de mercado, investigación, piloto, PoC o benchmark. No abrir tareas con confianza <=85 % o NE; replantearlas de forma autónoma y verificar la confianza antes de ejecutar. No esperar aprobaciones intermedias.

W5.T2 permanece separado: perfil real acreditado, pool/ociosidad y perímetro autorizados, receta, presupuesto y autorización expresa de activación. W5.T3 evaluará con trabajo ordinario autorizado la capacidad ociosa aprovechada, concurrencia útil, cambios integrados, calidad, plazo, costes y coordinación. Las alternativas existentes son complementos o referencias cuando proceda, no un gate de superioridad frente a modelos frontier. No realizar tráfico real sin autorización. No contabilizar nuevos cierres sin evidencias.

FODA: F: adaptador, grafo, perfiles, almacén y CI disponibles; D: integración funcional distribuida pendiente; O: agregar capacidad heterogénea y complementar el desarrollo asistido existente; A: sobreingeniería, escasez de perfiles y coste de coordinación. **GO para finalizar W4.T4/W5.T1; NO_GO operativo hasta W5.T2.** Progreso histórico 17/21 (81,0 %), W4 3/4, W5 0/3. No se añaden tareas R1–R3 al denominador.

## Replanificación vigente — backend especializado (2026-12-08)

La [ruta crítica de especialización](SPECIALIZATION-ROADMAP.md) sustituye la secuencia restante anterior. Conservar código y contratos, concentrar la entrega en CP1-A (validación utilizable + A01/A02), CP1-B (interfaz de lote) en paralelo y CP2 (aceptación integrada). A03 multiparche diferida, no resuelta; integración a cargo del consumidor y su CI. CP3 mantiene los gates de activación y evaluación del valor. Histórico 17/21; nueva entrega 0/3, CP3 bloqueada. **NO_GO operativo.** No añadir orquestación generalista ni repetir investigación.

#### Checkpoint del issue #3 (2026-12-08)

**Ficha de ejecución.** Clase `code`, tarea grande por la suite de aceptación, el gate de auditoría y la publicación. Cierre observable con A01–A03 verificados, PASS de W4.T4, aceptación distribuida de W5.T1 y evidencias publicadas en `main`. Estimación inicial de 2,16 millones de tokens medidos y 28 llamadas, basada en la mediana de la clase. Límite de tarea de 4,32 millones. Confianza global inicial registrada del 95 %. Ratificar la confianza estrictamente superior al 85 % para cada subtarea pendiente antes de iniciarla.

`main` se sincronizó con `origin/main` en `88adcb8`. A01 implementado localmente con una regla compartida en `internal/contracts/manifest.go` entre `internal/store/admission.go` e `internal/validation/verify.go`. La regresión en `internal/store/admission_test.go` admite `SyntheticChecks()` y rechaza valores reservados o vacíos e IDs con espacios finales. Verificación focal aprobada en Go 1.26.5:

```sh
GOTOOLCHAIN=local GOPROXY=off go test -count=1 ./internal/store ./internal/validation -run 'TestAdmission|TestCheckReport|TestAttestationBindsRepositoryEventAndAttempt|TestPassRequiresTimelyWitness'
```

**Consumo estimado.** Cinco tareas de código comparables completadas en este proyecto registraron entre 4 y 7 puntos porcentuales en 5 h y entre 0 y 1 en la semana. El tramo medido del issue consumió 543.000 tokens y 15 llamadas. La previsión usa esos rangos y descuenta el consumo observado. Los contadores son compartidos y su resolución es de un punto porcentual.

| Ventana | Coste del issue estimado | Coste observado | Coste pendiente estimado | Saldo al revisar la pausa | Saldo previsto sin reinicio |
| --- | ---: | ---: | ---: | ---: | ---: |
| 5 h | 4–7 puntos | 1 punto | 3–6 puntos | 20 % | 14–17 % |
| Semanal | 0–1 puntos | 0 puntos | 0–1 puntos | 27 % | 26–27 % |

**Reanudación.** Cambios locales pendientes de publicar. Quedan A02, A03, la preparación del flujo integrado, la auditoría focal de W4.T4 y la aceptación de W5.T1. Medir ambas ventanas antes de reanudar. Si el reinicio de 5 h a las 14:50 deja margen suficiente en ambas ventanas, aplicar el proceso ordinario. La ventana semanal reinicia el 10 de diciembre a las 08:38. Horarios de Madrid. Con el saldo medido, la ejecución anticipada requiere aprobación explícita para el alcance pendiente. El extremo superior estimado es de 6 puntos adicionales en 5 h y 1 punto semanal. Registrar en esta ficha el alcance y el consumo aprobados si el operador concede la excepción.

## Ajuste vigente de CP3 (2026-12-08)

[Política y ruta crítica actualizadas](SPECIALIZATION-ROADMAP.md#ajuste-vigente-cp3--compatibilidad-sin-acreditación-previa-obligatoria-2026-12-08). Se elimina acreditación histórica obligatoria y selección manual de modelos para parches de bajo riesgo en el alcance inicial. CP1–CP2 PASS histórico, CP3-A ajuste focal pendiente, CP3-B/C bloqueadas. Sin nuevos componentes ni benchmarks. Las referencias previas a acreditación obligatoria, A03 y tareas del alcance histórico no constituyen nuevos encargos. NO_GO operativo.
