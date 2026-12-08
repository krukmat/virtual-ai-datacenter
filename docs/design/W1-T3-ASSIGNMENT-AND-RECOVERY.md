# W1.T3 — Assignment, rejection and recovery rules

> **Política vigente desde 2026-12-08:** [ajuste CP3 — compatibilidad sin acreditación previa obligatoria](SPECIALIZATION-ROADMAP.md#ajuste-vigente-cp3--compatibilidad-sin-acreditación-previa-obligatoria-2026-12-08). Los requisitos de historial, elección de modelo y bloqueo por falta de acreditación de este documento son históricos para el alcance inicial. Se conservan autorización, compatibilidad, vigencia, revocación, correlación y validación independiente. No se habilita operación hasta el gate CP3-B.


Status: PASS de diseño. Responsable: ChatGPT. Fecha: 2026-12-07.
Dependencias: [W1.T1](W1-T1-DISTRIBUTED-TASK-CONTRACT.md), [W1.T2](W1-T2-MODEL-CAPABILITY-ACCREDITATION.md), [W0.T1](../audits/W0-T1-AI-HORDE-REUSABILITY-AUDIT.md). Esta especificación concreta las reglas ya previstas, no incorpora un scheduler o servicio independiente. AI Horde mantiene su matching nativo. VDC conserva la autoridad del proyecto.

## Decisión determinista del coordinador

Evaluar una revisión y el snapshot de dependencias con una misma versión de plan. La política se aplica en este orden; las preferencias nunca anulan un requisito duro.

| Orden | Regla | Resultado si no se cumple |
|---|---|---|
| 1 | Identidad, versión, manifest, autorización, referencias inmutables, ámbito y ausencia de ciclos. | RECHAZADA con código de causa; identidad repetida con contenido distinto: conflicto. |
| 2 | Revisión vigente y todas las dependencias aceptadas y vigentes. | BLOQUEADA si pendientes; OBSOLETA si revisión sustituida; REPLANIFICAR si dependencia termina sin salida válida. |
| 3 | Perfil acreditado para clase e impacto según W1.T2, evidencia vigente, presupuesto y perímetro de datos. | REPLANIFICAR o AGOTADA; cero solicitudes. |
| 4 | Cada worker elegible está explícitamente autorizado y pertenece al perfil; modelo, plantilla, contexto y salida caben sin degradación; soporte de chat y esquema estricto. | REPLANIFICAR si incompatibilidad intrínseca; BLOQUEADA si indisponibilidad temporal. |
| 5 | Margen de plazo y presupuesto para cola, inferencia, posible incertidumbre y validación. | BLOQUEADA solo si espera viable; AGOTADA si plazo o presupuesto expirado; de lo contrario REPLANIFICAR. |
| 6 | Selección entre opciones elegibles por coste esperado por parche validado y plazo, si hay estimaciones comparables; desempate por identificador estable. | Si la economía/plazo no pueden acotarse dentro de política, no despachar. No inventar estimaciones. |

La ausencia de un campo obligatorio o acreditación no se interpreta como compatibilidad. Un catálogo agregado de modelos no demuestra las capacidades de un worker concreto. Si no hay estimación comparable pero todos los costes y plazos están acotados por la política aprobada, se admite un desempate estable y se marca la economía como no demostrada. Si una tarea exige un límite remoto absoluto que Horde no puede garantizar, queda fuera del perfil inicial. No se cambia modelo, variante o destinatarios al recuperar un envío incierto.

## Concesión y envío

- Una transacción comprueba revisión, dependencias, perfil y presupuesto, reserva un único intento vigente con generación monotónica, plazo absoluto UTC, snapshot, solicitud exacta, instancia, cuenta, allowlist y operation_key. Persiste antes de enviar.
- POST nativo de chat asíncrono con n=1, esquema JSON estricto, contexto no recortable y workers explícitos. Las operaciones y campos son los de W1.T1, fijados al corte de W0.T1; no se inventan endpoints.
- Solo se considera candidato el estado terminal correcto con una generación, modelo/worker elegibles y salida íntegra. Ajustes que cambien las condiciones cualificadas, truncamiento o identidad incongruente invalidan el intento. Se intenta cancelar si corresponde y se conserva la causa.
- Mientras el backend mantenga la solicitud activa, VDC no duplica el intento por una interrupción interna. Sondea con backoff y presupuesto. No se basa en webhooks como única fuente.
- Un timeout de envío es ambiguo: repetir la misma clave, cuenta, instancia y cuerpo solo dentro de la retención segura y del plazo de concesión. Si no se conoce la ventana segura, detener reenvíos; conciliar o cerrar antes de otro intento. Un ID conocido que desaparece no demuestra que no haya habido cómputo ni gasto.
- Al cancelar o vencer, invalidar primero la concesión local, luego solicitar cancelación remota. Contabilizar posible ejecución y cobro duplicados. Nunca aceptar un resultado tardío.

## Máquina de estados y causas

Usar los estados de W1.T1: RECIBIDA, RECHAZADA, BLOQUEADA, LISTA, EN_CURSO, VALIDANDO, REPLANIFICAR, ACEPTADA, AGOTADA, CANCELADA, OBSOLETA. No añadir estados públicos; causas e intentos son datos auditables.

| Caso | Acción y transición |
|---|---|
| Dependencia pendiente / pool temporalmente vacío | BLOQUEADA hasta cambio observado o plazo; no envío. |
| Evidencia insuficiente, cambio material, perfil revocado | REPLANIFICAR, no enviar; invalidar intento afectado según política. |
| LISTA y reserva ganada | EN_CURSO; otros coordinadores no adquieren la misma revisión. |
| Resultado completo, correlación vigente | VALIDANDO; staging inmutable. |
| Fallo de infraestructura de CI | Repetir validación del mismo digest si hay presupuesto; no volver a inferir. |
| Fallo funcional del parche | Nuevo intento solo con diagnóstico autorizado y corrección identificable, mismos requisitos y presupuesto; si no, REPLANIFICAR. |
| Intentos sin aprendizaje, plazo o presupuesto agotados | REPLANIFICAR si hay alternativa explícita aprobada, en otro caso AGOTADA. |
| Validación y condiciones vigentes | ACEPTADA por transacción conforme a W1.T4. |
| Cambio de commit/contrato/dependencia | OBSOLETA para revisiones afectadas transitivamente; conservar historia y generar nueva revisión aprobada. |
| Cancelación | CANCELADA; la generación anterior no puede publicar. |

Replanificar implica congelar una interfaz, cambiar contexto autorizado, recortar un cambio con su propio criterio verificable o utilizar un perfil ya acreditado; cada revisión o unidad hija vuelve a superar todos los filtros. Mantener el gate conjunto de integración. No asignar una unidad demasiado compleja solo porque un nodo esté libre. Si no existe una opción elegible, devolver al flujo normal del proyecto sin invocar automáticamente otro servicio.

## Criterios de aceptación para implementación posterior

| Caso determinista | Resultado esperado |
|---|---|
| Modelo compatible declarado pero sin acreditación | Cero envíos, causa CAPABILITY_NOT_ACCREDITED. |
| Worker autorizado pero fuera de perfil o de perímetro | Cero envíos, causa PROFILE_OR_DATA_POLICY. |
| Perfil apto pero sin capacidad temporal | BLOQUEADA y reevaluación acotada; sin sustitución implícita. |
| Dos despachos concurrentes de una revisión | Una concesión local vigente; misma clave para recuperación del mismo envío. |
| Envío ambiguo fuera de retención / plazo | No replay; cierre e incertidumbre de cómputo registrada. |
| Resultado tardío o cancelado | Cero publicaciones. |
| Cambia una interfaz compartida | Invalidación de revisiones dependientes, incluso aceptadas históricamente. |
| Fallo de CI por infraestructura vs fallo de parche | Revalidación del digest vs nueva generación solo con corrección autorizada. |

Estos son requisitos de pruebas futuras de implementación, no ejecuciones efectuadas ni experimentos.

FODA: F: filtros verificables y matching reutilizado. D: capacidad/disponibilidad externa y estimación de coste imperfectas. O: paralelizar parches verdaderamente independientes. A: carreras, cambios de contrato y perfiles escasos. Comparación: GO para reglas en el coordinador existente; NO_GO para duplicar el scheduler de Horde, introducir un motor de workflow adicional o fallback automático.

Confianza de ejecución de diseño: 93% estimada, basada en estados y contratos ya documentados, separación de autoridades y tabla exhaustiva de casos críticos. No acredita semánticas en ejecución. Decisión: GO documental; operación condicionada a perfil, instancia, CI y gates reales.
