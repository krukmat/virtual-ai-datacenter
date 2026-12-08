# W2.T2 — Adaptador nativo de AI Horde

8 de diciembre de 2026 · [Roadmap aprobado](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md) · [Base Go](W2-T1-FRAMEWORK-FOUNDATION.md)

**GO para cerrar W2.T2 con evidencia local. NO_GO para activar inferencia real.** La revisión de referencia de W0.T1 es `f2e60fafd2cf503137240f6f436d2f8f122f540d`. La revisión estática y las respuestas controladas justificaron una confianza de ejecución del 95 % para implementar, verificar y documentar el alcance. [Auditoría W0.T1](../audits/W0-T1-AI-HORDE-REUSABILITY-AUDIT.md)

## Contrato contrastado

| Superficie | Mapeo en `internal/horde` | Evidencia fijada |
| --- | --- | --- |
| Submit | `POST /api/v2/generate/chat/async` con `apikey` y `Client-Agent`. Envía un modelo, mensajes de texto, `max_completion_tokens`, `n: 1` y esquema estricto. Fija `only`, `conformance: strict`, `context_fit: reject`, `max_context_length`, `max_kudos` y `operation_key`. Lee ID, kudos y avisos. `202` indica alta y `200` indica replay. | [Rutas y opciones](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/docs/reference/chat_requests.md#routes) · [Controlador de submit](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/horde/apis/v2/kobold.py#L1134-L1247) |
| Clave y correlación | `Prepare` congela los bytes y `Submit` liga su SHA-256, instancia, cuenta, clave y UUID nativo. `Status` verifica la referencia frente al cuerpo preparado. El status nativo se identifica por el UUID de la ruta. El servidor aplica la clave por cuenta durante la vida de la fila. El conflicto nativo es `400 OperationKeyConflict`. | [Clave de operación](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/docs/reference/chat_requests.md#operation-key) · [Búsqueda de la clave](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/horde/database/text_functions.py#L425-L453) |
| Status | `GET /api/v2/generate/chat/status/{id}`. Conserva `is_possible` como señal temporal. Expone ajustes y fallo. Entrega candidato si `done`, sin fallo ni ajustes, con una generación `ok` y `finish_reason: stop`, modelo y worker previstos y contenido de asistente válido. Un ajuste de salida puede ocurrir aun con `context_fit: reject`. | [Estado final](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/docs/reference/chat_wire_examples.md#status-when-done) · [Ajustes](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/docs/reference/chat_requests.md#context-adjustments) |
| Cancel | `DELETE` sobre el recurso de chat. Devuelve una observación anterior a la cancelación. El trabajo en curso puede terminar después. Un `404` para un ID conocido se devuelve como solicitud no encontrada para reconciliación. GET y DELETE utilizan la correlación por ruta y no envían la clave de API. | [Controladores de consulta y cancelación](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/horde/apis/v2/kobold.py#L854-L984) |
| Errores | `APIError` conserva HTTP, `rc` y `Retry-After` cuando están disponibles. Distingue conflicto de clave, pérdida de solicitud, modelo desconocido, falta de worker, coste, autorización, límites de tasa, indisponibilidad y rechazo. El error de transporte preserva la causa para `errors.Is`. Una respuesta exitosa mal formada devuelve `ErrProtocol`. | [Errores nativos de submit](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/horde/apis/v2/kobold.py#L1134-L1177) · [Modelo de error](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/horde/apis/models/v2.py#L2049-L2070) |

El coordinador debe conservar antes del primer POST los bytes que entrega `PreparedRequest.Body()`, la instancia, la cuenta, la clave y la concesión del intento. Un envío incierto puede haber sido admitido. Se recupera con el mismo cuerpo, instancia, cuenta y clave dentro de la ventana segura de retención y de la concesión. Si se reconstruye la petición, se coteja su cuerpo con los bytes persistidos antes del reenvío. El adaptador realiza una llamada por operación. La persistencia, los plazos, el backoff y la invalidación previa al cancel corresponden al coordinador. El límite de kudos controla la estimación nativa. [Contrato de recuperación](W1-T1-DISTRIBUTED-TASK-CONTRACT.md#correspondencia-con-la-api-nativa-de-ai-horde)

`PatchProposal` exige exactamente `patch` y `files`, tipos correctos, Unicode válido, un único objeto y rutas relativas únicas en sintaxis portable. El adaptador comprueba el límite de bytes del diff fijado por el llamador y reconoce la cabecera y el inicio de un hunk unificado. El cliente aplica un límite de 16 MiB al cuerpo HTTP de respuesta. La validación completa del diff, su ámbito, su correspondencia con los archivos declarados y su aplicación a la base pertenecen al CI aislado. [Contrato de validación](W1-T4-INDEPENDENT-VALIDATION.md)

`NewClient` exige HTTPS para instancias externas. La excepción HTTP de pruebas admite IP literales de loopback, como `127.0.0.1` y `[::1]`, mediante una comprobación local sin DNS.

## Evidencias reproducibles

Desde la raíz, con Go 1.26.5 en macOS ARM64. Los comandos de Go se ejecutaron con `GOTOOLCHAIN=local` y `GOPROXY=off`.

| Evidencia | Resultado |
| --- | --- |
| `go test -count=1 ./...` | PASS. Pruebas de contrato con HTTP en loopback o transporte sustituido. |
| `TestNewClientTransportPolicy` | HTTPS externo, excepción HTTP de loopback IPv4 e IPv6 y rechazo de HTTP en nombres y direcciones ajenas a loopback. |
| `TestNativeChatLifecycle` y `TestSubmitRecoversAfterUncertainResponse` | Rutas y cabeceras nativas, esquema exacto, 202/200, replay tras respuesta truncada, mismo cuerpo y correlación, consulta y snapshot anterior a cancelar. |
| `TestHTTPFailuresExposeStatusAndReturnCode`, `TestCancelledContextAndRedirect` y `TestRejectMismatchedCorrelationBeforeHTTP` | Refusos nativos, 404, 429 y 5xx, cancelación de contexto, protección contra redirecciones y rechazo local de referencias incompatibles. |
| `TestPrepareRejectsUnsupportedRequests`, `TestStatusRequiresAnEligibleCompleteGeneration` y `TestStrictPatchProposal` | Validación de entrada, ajustes, fallos y generaciones incompatibles, campos ausentes, desconocidos o duplicados, Unicode, datos posteriores, límite del diff y rutas. |
| `CGO_ENABLED=1 go test -race -count=1 ./internal/horde` | PASS. La detección de carreras usó el compilador local de macOS. |
| `CGO_ENABLED=0 go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go mod tidy -diff`, `go list -m all` y `gofmt -l internal` | PASS. Solo el módulo VDC, sin diferencias de módulos ni de formato. |

## FODA y decisión

| Fortalezas | Oportunidades | Debilidades | Amenazas |
| --- | --- | --- | --- |
| API nativa fijada, cuerpo estable por intento, fallos distinguibles y pruebas reproducibles con la biblioteca estándar. | W2.T3 puede conectar perfiles y allowlists acreditados. W2.T4 puede verificar compatibilidad usando el mismo contrato. | Las pruebas simulan disponibilidad, cancelación y replay. El horizonte de retención y la observación por instancia siguen por verificar. | Deriva de API, caducidad de la fila, cambios de capacidad y cómputo tardío tras el cancel. |

**GO** para usar el adaptador como base de las siguientes tareas del roadmap. **NO_GO** para tráfico real hasta acreditar el perfil y verificar el perímetro, la instancia y el CI según el gate de activación. La verificación de W2.T2 produjo cero solicitudes de inferencia. [Gate de activación](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md#evidencia-mínima-y-activación)
