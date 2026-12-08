# W3.T1-A — Persistencia transaccional local

8 de diciembre de 2026 · Base `158f7aed` · **GO documental, confianza de ejecución del diseño del 93 %**. El contrato de concurrencia está definido en W1, el adaptador expone los bytes que se deben conservar y la biblioteca estándar de Go 1.26.5 ofrece las primitivas elegidas. La ejecución de W3.T1-B requiere un gate propio. [Asignación y recuperación](W1-T3-ASSIGNMENT-AND-RECOVERY.md) · [Roadmap](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md) · [Decisión tecnológica](W2-T1-TECHNOLOGY-DECISION.md)

## Decisión

Guardar el estado completo del coordinador en un archivo versionado, sustituido atómicamente bajo un bloqueo exclusivo del sistema operativo. Cada proceso que usa el mismo almacén adquiere `flock` sobre el mismo archivo de bloqueo. El directorio es local, privado y reside en un solo host. El soporte inicial se acota a Darwin y Linux con un sistema de archivos local que cumpla las condiciones de sustitución y sincronización. En otros sistemas, la apertura del almacén devuelve un error de plataforma no soportada. La base de W2.T1 aporta evidencia de compilación cruzada de los contratos y de ejecución en el host macOS. El almacén requiere su propia evidencia de ejecución. [Base Go](W2-T1-FRAMEWORK-FOUNDATION.md#verificación-y-entrega)

El estado completo permite confirmar en una sola escritura la identidad, el cambio de revisión o concesión, el presupuesto y su historial. Es apropiado para un estado pequeño y acotado. Una solución en memoria perdería el historial al reiniciar. Un diario local añadiría recuperación y compactación. SQLite embebido ofrecería transacciones e índices y exigiría incorporar y mantener un driver de Go. Si el almacén necesita otro sistema operativo, otro ámbito de concurrencia o un tamaño que haga inviable reescribir todo el estado, se reevalúa la decisión.

## Estado e invariantes

| Registro | Identidad y garantías |
| --- | --- |
| Evento | `(ProjectID, EventID)`, SHA-256 de los bytes de entrada que fijan el evento y referencia estable al lote. Repetir identidad y digest recupera el registro original. Reutilizar la identidad con otro digest registra un conflicto y conserva el original. La huella usa los bytes fijados al admitir, con independencia de cómo se codifique el archivo de estado. |
| Revisión | `contracts.TaskRevision` identifica proyecto, tarea y ordinal positivo. El puntero vigente por proyecto y tarea se comprueba y actualiza dentro de la transacción. El manifiesto y el snapshot de ejecución, una vez fijados, conservan copias independientes de los bytes autorizados y sus digests. La sustitución conserva la revisión y su historial. |
| Concesión e intento | ID de intento, revisión, generación creciente por revisión, vencimiento absoluto UTC, referencia al snapshot, reserva de presupuesto y `profiles.Ref{ID, Revision}`. La concesión fija instancia, cuenta, allowlist, `operation_key`, cuerpo exacto de `PreparedRequest.Body()` y su SHA-256, junto con los límites locales de respuesta que no viajan en ese cuerpo. La correlación nativa, cuando se conoce, se conserva con los campos de `horde.RequestRef`. Un ID nativo repetido y coincidente es idempotente. Una correlación distinta queda como conflicto y preserva la anterior. Las credenciales viven fuera del estado. |
| Historial | Hora UTC, actor, causa, identidades y correlaciones de cada transición. El historial y el nuevo estado se confirman juntos. Los diagnósticos y registros de errores excluyen credenciales y cuerpos. Las copias autorizadas del manifiesto, el snapshot y la petición quedan en la parte privada del estado. |

[Identidad y trazabilidad](W1-T1-DISTRIBUTED-TASK-CONTRACT.md) · [Tipos del manifiesto](../../internal/contracts/manifest.go) · [Solicitud preparada](../../internal/horde/request.go) · [Referencia nativa](../../internal/horde/client.go)

Cada mutación comprueba sus precondiciones contra el estado leído bajo el bloqueo. Reservar exige que la revisión siga vigente y en `LISTA`, que no tenga otra concesión vigente y que el presupuesto permita la operación. La reserva cambia el estado a `EN_CURSO` en la misma escritura que incrementa la generación y registra el intento. La clave de operación se fija por intento y es única en su instancia y cuenta. Los consumidores cotejan revisión, ID y generación antes de cambiar el estado de un intento. En el instante de vencimiento, `ahora >= vencimiento`, la concesión ya es inválida. Una cancelación, expiración o sustitución retira la concesión en la misma transacción que registra su causa. Los efectos remotos esperan confirmación durable. La vigencia de dependencias, acreditaciones y autorizaciones se incorporará en los gates que las consumen. [Reglas de concesión](W1-T3-ASSIGNMENT-AND-RECOVERY.md#concesión-y-envío) · [Contrato de publicación](W1-T4-INDEPENDENT-VALIDATION.md#validación-en-cuatro-pasos)

## Confirmación y recuperación

1. Inicializar explícitamente en un directorio dedicado preexistente con acceso restringido a la identidad del coordinador. La apertura normal exige el archivo de estado, incluso si el contenido inicial está vacío. El archivo de bloqueo permanece en el directorio, con el mismo inodo, entre transacciones y reinicios. Cada operación lo abre por separado, intenta adquirir el bloqueo sin esperar y libera el descriptor al terminar. La contención conserva el estado y permite que el consumidor decida si reintenta dentro de su plazo. La espera del bloqueo admite cancelación antes de comenzar la mutación. Renombrar o borrar ese archivo mientras se usa el almacén rompería la exclusión.
2. Leer el archivo de estado bajo el bloqueo. Comprobar tamaño, versión, SHA-256 sobre los bytes serializados del estado e invariantes antes de usarlo. Un archivo ausente, dañado o de versión desconocida hace fallar la apertura. Los temporales son residuos de escritura y pueden limpiarse únicamente bajo el bloqueo. El único estado recuperable es el archivo publicado.
3. Aplicar la mutación a una copia independiente y preparar el estado siguiente. Escribirlo en un temporal privado del mismo directorio, comprobar la escritura completa, ejecutar `Sync` y comprobar `Close`. Sustituir el archivo de estado con `Rename` y ejecutar `Sync` sobre el directorio antes de liberar el bloqueo y devolver éxito. La inicialización usa la misma secuencia.
4. Si el fallo ocurre antes de sustituir el archivo, el estado confirmado sigue siendo el anterior. Si la sustitución pudo ocurrir y falta confirmar el directorio, devolver un resultado indeterminado. Una vez iniciada la sustitución, el resultado se decide por la confirmación del almacenamiento, aunque se cancele la llamada. Un proceso que reabre o reintenta debe cotejar la misma identidad y estado bajo el bloqueo y confirmar la sincronización del directorio antes de reconocer una mutación observada como durable, incluso si el reintento no requiere reescribir. Los errores indeterminados y de almacenamiento impiden enviar, cancelar o publicar a partir de esa operación. Un conflicto de dominio puede confirmarse como resultado de la transacción que conserva su evidencia.

Una caída del proceso deja visible un estado completo anterior o posterior y libera el bloqueo. La sincronización del archivo y su directorio es una precondición de confirmación. El comportamiento ante la pérdida de energía depende de que el sistema de archivos y el dispositivo respeten las garantías de sustitución y escritura. Las pruebas de caída del proceso verifican esa recuperación y dejan pendiente la evidencia de pérdida de energía. El contrato exige un volumen local con semántica verificada, sin montajes de red ni directorios replicados.

El tamaño máximo inicial es **64 MiB serializados** para el estado completo, incluidos cuerpos e historial. Es un límite de diseño que acota lectura y reescritura. Antes de admitir nuevas revisiones o concesiones se comprueba el espacio necesario dentro de ese límite, con margen calculado para registrar su cierre o invalidación. Si falta capacidad se rechaza la operación sin efectos externos. La retención del contenido autorizado se rige por la política del proyecto y se aplica también a residuos temporales y copias operativas. La sustitución del archivo y la eliminación lógica por retención no garantizan borrado físico.

## Gates de implementación

- **W3.T1-B, núcleo local.** La escritura y recuperación, la identidad de eventos, las revisiones, la exclusión y los cambios de concesión se pueden probar con datos sintéticos. La concesión consume el tipo `profiles.Ref` de W2.T3-A. La vigencia del perfil se comprobará al incorporar el registro durable de W2.T3-B en la admisión de W3.T3. W2.T4 certifica la compatibilidad del adaptador. El plan permite implementar el núcleo con los bytes y la correlación que ya expone W2.T2. [Plan de implementación vigente](IMPLEMENTATION-ROADMAP.md)
- **Evidencia ordinaria prevista.** Dos procesos sobre el mismo directorio disputan una concesión y solo uno la obtiene. Los reintentos, conflictos, obsolescencia y vencimiento conservan los resultados previstos tras reabrir. Se comprueba la independencia de los datos guardados, la conservación de los bytes y la correlación, el límite de tamaño y el margen de cierre. Fallos antes y después de `Rename`, caída del proceso y lecturas de archivos ausentes, truncados o de versión incompatible ejercitan las rutas de error. Las pruebas locales se acompañan de compilación, análisis, detector de carreras y comprobación de las plataformas objetivo. Compilar para otra plataforma solo acredita que compila.
- **Trabajo posterior.** W3.T2 resuelve snapshots y dependencias y aplica la invalidación transitiva. W3.T3 comprueba la admisión. W3.T4 realiza despacho y conciliación con la misma identidad dentro del plazo y la retención permitida. W4.T3 añade la publicación transaccional de una única referencia validada por revisión. La activación operativa sigue bajo W5.T2. [Recuperación del adaptador](W2-T2-AI-HORDE-NATIVE-API-ADAPTER.md#contrato-contrastado) · [Gate de activación](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md#evidencia-mínima-y-activación)

La confianza del diseño se apoya en la revisión estática de los contratos y del código existente y en la disponibilidad de Go 1.26.5 en macOS ARM64. W3.T1-A deja documentadas las pruebas de la implementación. W3.T1-B requiere una confianza de ejecución propia estrictamente superior al 85 % antes de comenzar.

## W3.T1-B3 — Contrato de concesión listo para implementación (revisión 2026-12-08)

Base: `cf0ec363820c1bdef9c9a8281e5f681b5a8041eb`. Responsable de esta revisión: ChatGPT. Se concreta el punto de reanudación, sin alterar los requisitos de W1.T3, W2.T2 o los límites de soporte del almacén. **GO de diseño; NO_GO de implementación en el entorno de revisión.**

### Frontera con el código existente

- `internal/store/store.go`: `validTask` exige actualmente `RECIBIDA` para la revisión vigente y `OBSOLETA` para las anteriores. Al incorporar concesiones, extender la validación para comprobar el estado, el intento y la generación conjuntamente; no relajarla de forma genérica.
- `internal/store/records.go`: `RecordRevision` sustituye la revisión vigente dentro de `updateState`. La sustitución de una revisión con concesión vigente debe retirar la concesión y registrar la causa en esa misma transacción; no realizar cancelación de red desde el almacén.
- `internal/horde/request.go`: `PreparedRequest.Body()` ya devuelve los bytes congelados, pero los campos de destino, clave, modelo, allowlist, digest y límite local son privados. Exponer una copia de metadatos de esa preparación, sin credenciales y sin referencias mutables. No reconstruir una solicitud para enviarla sin cotejar los bytes exactos y los metadatos almacenados.
- `internal/horde/client.go`: `RequestRef` contiene destino, clave, digest y UUID remoto. Usar esos campos como referencia nativa persistida, no como identidad local del intento.
- `internal/profiles`: usar `profiles.Ref` exacto. La aprobación durable y el gate de dependencias pertenecen a W2.T3-B, W3.T2-B y W3.T3. No permitir que B3 eluda esos gates; las pruebas de B3 pueden preparar internamente un estado LISTA coherente, sin publicar una API que fuerce arbitrariamente ese estado.

### Operaciones e invariantes

Los nombres siguientes son semánticos, no una API pública adicional ni una obligación de crear paquetes. Se materializan en el almacén existente y mediante su única frontera de transacción.

| Operación | Precondiciones y postcondiciones |
| --- | --- |
| Reservar | Revisión vigente y LISTA, sin concesión activa, identidad de intento nueva, perfil exacto, snapshot fijado, destino y cuenta autorizados por el gate que consumirá la reserva, plazo de concesión positivo y no posterior al deadline, presupuesto disponible. Incrementa generación sin overflow, conserva bytes exactos y digest, modelo, workers, límite local de respuesta y coste reservado; cambia a EN_CURSO y registra historial en una transacción. No enviar desde aquí. |
| Vincular receipt | Revisión, intento y generación vigentes; comparar destino/cuenta, clave y SHA-256 de los bytes. UUID nativo válido. Mismo receipt: idempotente; distinto UUID para la misma identidad o reutilización del UUID por otro intento en la misma instancia: conflicto sin reemplazo. Un receipt tardío nunca reactiva la concesión. |
| Verificar vigencia | Evaluar la identidad completa y el plazo bajo el bloqueo, no con una copia leída antes de adquirirlo. En el límite `ahora >= vencimiento` la concesión ya es inválida. El consumidor debe volver a cotejar vigencia antes de realizar efectos; la red no forma parte de una transacción local y no se garantiza atomicidad remota. |
| Cerrar/invalidar | Registrar resultado/cause y retiro de la concesión en la misma escritura. La generación no retrocede, la correlación permanece histórica y ningún candidato tardío se vuelve elegible. No devolver presupuesto incierto como si no hubiese habido cómputo. La cancelación remota pertenece al consumidor después de confirmación durable. |
| Reabrir/reconciliar | Si hubo fallo de almacenamiento o resultado indeterminado, reabrir bajo bloqueo, cotejar identidad y estado y confirmar directorio antes de autorizar efectos. No crear un intento nuevo por incertidumbre ni reutilizar una clave fuera de retención segura. |

Guardar la unicidad local de `(instancia, cuenta, operation_key)` también para intentos cerrados mientras exista su historial; la vida de la fila remota no es garantía de la unicidad VDC. Mantener el UUID remoto cualificado por instancia. La pertenencia del perfil al proyecto y su revocación se revalidarán transaccionalmente en W3.T3 y antes de publicación. B3 no acredita perfiles ni produce tráfico de red.

### Margen durable de cierre

El límite físico existente es `maxStateSize - headerSize` para el payload, no 64 MiB disponibles además de la cabecera. La reserva debe dejar capacidad para registrar cierre, expiración, sustitución y correlación de los intentos ya concedidos, aun cuando se acepten nuevas mutaciones. Definir los tamaños máximos de los campos que esas operaciones incorporan (identificadores, causa enumerada, receipt, timestamps e historial), antes de calcular sus cotas serializadas. No guardar cuerpos de error arbitrarios en el historial.

La condición de admisión de una mutación ordinaria es:

```text
bytes del estado siguiente serializado
+ suma de márgenes pendientes de todas las concesiones vigentes
<= maxStateSize - headerSize
```

La cota debe incluir el crecimiento real de JSON, mapas, caracteres escapados y transiciones obligatorias; se calcula con el mismo serializador del almacén y límites de campos comprobados, no con una estimación de tokens. Al registrar una transición reservada, consumir su margen sin permitir que el resto de mutaciones lo ocupen. Cierre y obsolescencia deben poder registrarse incluso cuando ya se deniegan nuevas admisiones por capacidad. Una pérdida de espacio físico o error de fsync sigue siendo un fallo cerrado, no una garantía de escritura. Si no puede demostrarse la cota, no abrir la concesión. No implementar compactación, journal, otro almacenamiento ni retención física en B3.

### Gate de aceptación específico de B3

| Caso | Evidencia exigida |
| --- | --- |
| Dos procesos compiten por una revisión LISTA | Una sola reserva persistida; perdedor recibe contención o rechazo, sin nueva generación ni efecto remoto. |
| Reinicio tras reserva y tras receipt | Misma identidad, generación, bytes, digest, cuenta y perfil; mismo receipt no duplica historial; receipt incompatible no reemplaza. |
| Deadline, expiración en el límite, cancelación y revisión sustituida | Exclusión del intento antiguo antes de cualquier nuevo efecto; el estado y el historial se mantienen coherentes tras reabrir. |
| Generación agotada, presupuesto agotado, clave/UUID duplicados | Rechazo sin wraparound, sin sobreescritura y sin cómputo remoto. |
| Fallo antes/después de Rename o sincronización | No se autoriza efecto si no hay confirmación; reconciliación por la identidad original. |
| Estado próximo al límite | Nuevas mutaciones no invaden el margen de cierre; cierre o invalidación se registra bajo el límite; si no cabe inicialmente, cero concesiones. |
| Revisión recibida sin admisión / perfil no fijado | No hay reserva utilizable; las pruebas controladas no habilitan un bypass de producción. |
| Regresión | Suite vigente, detector de carreras, build, vet, formato y módulo; ejecución real del almacén en el sistema soportado. Compilación cruzada no equivale a certificar durabilidad. |

Responsable de implementación y verificación: ChatGPT si dispone de entorno compatible; el responsable alternativo solo se asigna explícitamente. No se repiten W3.T1-B1/B2 ni la auditoría upstream. Antes de abrir B3 deben estar disponibles el checkout íntegro del HEAD, Go 1.26 (preferentemente la versión verificada 1.26.5) y un filesystem local compatible. Revisar de nuevo el HEAD y el presupuesto si se usa una sesión de Codex.

**Evidencia de esta revisión:** HEAD y fuentes de store/horde/profiles/contratos accesibles por el conector GitHub; `go version` del entorno disponible devuelve go1.23.2 linux/amd64; `GOTOOLCHAIN=go1.26.5 go version` falla al resolver proxy.golang.org; el checkout directo GitHub tampoco resuelve DNS. No hay un checkout compilable con el toolchain exigido en este entorno. No se modifica go.mod ni se sustituye el compilador para simular una certificación. No se ejecutan nuevas pruebas ni inferencias. No existe una medición de tokens desglosada de esta sesión.

**Confianza:** 92% estimada para la especificación documental acotada, sustentada en el código existente y los contratos fijados. Confianza de implementación y verificación conjunta: no evaluable por encima del 85% con el entorno disponible; se bloquea, no se asigna una probabilidad ficticia. FODA: fortalezas, invariantes concretos y reutilización del almacén; debilidades, ausencia de toolchain compatible y escritura de estado completo; oportunidades, eliminar ambigüedades de la ruta crítica; amenazas, carreras, falta de margen de cierre y validación insuficiente. **GO para este contrato de detalle; NO_GO para ejecutar/certificar B3 y para activación operativa.**
