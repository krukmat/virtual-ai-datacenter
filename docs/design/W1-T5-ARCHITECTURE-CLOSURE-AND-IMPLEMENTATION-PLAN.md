# W1.T5 — Architecture closure & implementation plan

Fecha: 2026-12-07. Responsable de diseño y auditoría: ChatGPT. Implementación propuesta: Codex. Base revisada: `6298edabd8c62bf23af0d916c19bb4b1ae823f60`.

La secuencia y la evidencia de ejecución se mantienen en el [roadmap de implementación](IMPLEMENTATION-ROADMAP.md). La [vista de alto nivel vigente](HIGH-LEVEL-ARCHITECTURE.md) amplía el diagrama original sin modificar los contratos de esta decisión histórica.

## Decisión y alcance

GO de cierre documental de W1 con [T1](W1-T1-DISTRIBUTED-TASK-CONTRACT.md), [T2](W1-T2-MODEL-CAPABILITY-ACCREDITATION.md), [T3](W1-T3-ASSIGNMENT-AND-RECOVERY.md) y [T4](W1-T4-INDEPENDENT-VALIDATION.md). NO_GO de activación operativa. [W0.T1](../audits/W0-T1-AI-HORDE-REUSABILITY-AUDIT.md) sigue siendo la base de reutilización. T2 concreta y sustituye solo la exigencia estadística universal de T1; T3 y T4 desarrollan sus reglas sin modificar el scope. No se aprueba un fork, proveedor alternativo automático, plataforma generalista independiente, nueva infraestructura ni entrenamiento distribuido. La primera unidad continúa siendo un parche de software acotado, verificable, contra base inmutable.

```mermaid
flowchart TD
    A[Proyecto: evento, plan y contrato] --> B[VDC: manifiesto, estado, perfiles y dependencias]
    B --> C{Admisión por requisitos duros}
    C -->|No| R[Bloquear o replanificar]
    C -->|Sí| H[Adaptador API nativa de AI Horde]
    H --> W[Worker autorizado: inferencia idle]
    W --> H
    H --> V[VDC: candidato inmutable]
    V --> I[CI existente: validación independiente]
    I -->|FAIL| R
    I -->|PASS vigente| P[VDC: publicación única]
    P --> M[Proyecto: gate conjunto e integración]
```

Responsabilidades mínimas, no microservicios: (1) coordinador con estado durable y perfiles; (2) adaptador productor de chat nativo; (3) interfaz al CI existente y referencias a artefactos. El proyecto aporta plan, política, receta y control de merge. Horde conserva workers, colas, matching y recuperación interna. La política de ociosidad es responsabilidad del operador/supervisor del worker. La publicación y deduplicación son responsabilidad de VDC. No se añade catálogo de modelos externo ni scheduler redundante.

## Gates y roadmap reconciliado

Se fusionan tareas que T1–T4 ya definieron, se adelanta persistencia antes de despacho/recuperación y seguridad antes de ejecutar código. La prueba de contratos de implementación forma parte de la entrega normal de cada módulo, no es un PoC, piloto ni benchmark. No se ejecutan tareas sin confianza individual estrictamente superior al 85%. Para implementación futura no hay evidencia de toolchain, lenguaje decidido, entorno CI, instancia ni perfiles efectivos; NE significa no evaluable con evidencia suficiente y, por tanto, NO_GO de ejecución hasta replantear. No se asigna un porcentaje ficticio.

| Task | Responsable | Dependencia | Objetivo / aceptación | Confianza y permiso |
|---|---|---|---|---|
| W2.T1 | Codex | W1 | Definir y justificar toolchain portable, layout mínimo, contratos de tipos y comandos reproducibles; README y tests ordinarios de descubrimiento; sin infraestructura nueva. Separar decisión de stack de cualquier cambio de comportamiento. | Diseño de stack: 90% preliminar por repositorio documental y contratos disponibles; scaffolding condicionado a verificar toolchain real. |
| W2.T2 | Codex | W2.T1 | Adaptador API productor (submit/status/cancel, errores, campos y operation_key), sin red real en tests de contrato; versión upstream fijada. | NE: verificar toolchain y referencias de contrato antes de ejecutar. |
| W2.T3 | Codex | W2.T2 | Registro de perfiles y observaciones de capacidad/allowlist; evidencia, expiración y revocación; sin atribuir aptitud a catálogo. | NE: depende de representación y persistencia elegidas. |
| W2.T4 | Codex; auditoría ChatGPT | W2.T2–T3 | Certificación de compatibilidad estática y tests de contrato del adaptador; distinguir estado simulado de una instancia real. | NE: depende de evidencias anteriores; operación real bloqueada. |
| W3.T1 | Codex | W2 | Persistencia transaccional, identidad de eventos, revisiones, concesiones e historial; invariantes de unicidad y recuperación demostradas en tests normales. | NE: mecanismo transaccional aún no elegido. |
| W3.T2 | Codex | W3.T1 | Dependencias, snapshots, DAG e invalidación transitiva; casos de ciclos, deduplicación y cambios de contrato. | NE: depende de W3.T1. |
| W3.T3 | Codex | W3.T1–T2, W2.T3 | Gate de admisión determinista; rechazos por perfil/privacidad/contexto/plazo producen cero envíos. | NE: contratos del registro y estado pendientes de implementación. |
| W3.T4 | Codex | W3.T1–T3 | Despacho, conciliación y recuperación acotados según T3; carreras, timeout, expiración y cancelación no publican resultados tardíos. | NE: requiere adaptador y transacciones verificados. |
| W4.T1 | Codex | W3 | Staging y control de artefactos; digest, ámbito, rutas y permisos; rechazo de candidatos fuera del contrato. | NE: almacenamiento y modelo de amenazas de ejecución por fijar. |
| W4.T2 | Codex | W4.T1 | Integrar CI existente mediante receta, identidad e informe autenticado; aislamiento antes de ejecutar código. | NE: no se ha identificado CI del proyecto consumidor. |
| W4.T3 | Codex | W4.T1–T2, W3.T1 | Publicación idempotente, vigencia, evidencia y gate de composición; autoridad de merge externa. | NE: depende de CI y persistencia. |
| W4.T4 | ChatGPT | W4.T1–T3 | Auditoría documental y de evidencias: seguridad, contratos y trazabilidad; fallos quedan bloqueantes. | NE: requiere resultados de implementación. |
| W5.T1 | Codex; auditoría ChatGPT | W4 | Certificación funcional del flujo integrado, incluida recuperación y seguridad, con evidencias ordinarias de aceptación. | NE: no hay implementación ni entorno autorizado. |
| W5.T2 | ChatGPT + Codex | W5.T1, perfil/instancia/CI reales | Gate de activación: perfil acreditado, pool autorizado, restricciones efectivas, ociosidad verificable y CI suficiente; comprobar criterios de T1. | NE: no existe evidencia operativa; no ejecutar sin autorización de activación. |
| W5.T3 | ChatGPT + Codex | W5.T2 | Evaluar calidad, plazo y coste por cambio integrado con datos del trabajo autorizado; documentación operativa y GO/NO_GO final. | NE: no hay datos reales; sin piloto ni benchmark añadido. |

W2.T1 es el siguiente encargo elegible exclusivamente para diseño técnico de stack y estructura; deberá volver a evaluar su confianza antes de escribir código, separar o replanificar cualquier parte con confianza <=85%. El roadmap no autoriza automáticamente implementación de las tareas posteriores. Codex no debe iniciar una actividad con NE. La política de acreditación de modelos no es la política de confianza de ejecución del proyecto.

## Evidencia mínima y activación

Antes de permitir tráfico real: proyecto consumidor y clase verificable, historial suficiente de un perfil, workers y servidor autorizados, límites efectivos y contrato de chat comprobables, política de ociosidad local, credenciales acotadas, CI aislado con receta e identidad, presupuestos y plazos aprobados. Sin cualquiera de estas condiciones, cero despachos. No se considera que la API pública, el nombre del modelo, el número de workers o la disponibilidad del servidor prueben capacidad útil. La economía debe comparar coste por cambio integrado a igual calidad/plazo contra el flujo actual incluyendo coste de inferencia, CI, retrabajo, revisión y coordinación. No se presume ahorro ni se amplía infraestructura para conseguirlo.

## Aceptación de W1 y límites

| Task | Evidencia documental | Resultado |
|---|---|---|
| W1.T1 | Contrato versionado de manifiesto, estados, API y validación | PASS |
| W1.T2 | Política de evidencia externa y admisión, riesgo y revocación | PASS diseño; ningún perfil acreditado |
| W1.T3 | Reglas ordenadas, transiciones y casos deterministas | PASS diseño |
| W1.T4 | Contratos candidato/CI/publicación e integración | PASS diseño |
| W1.T5 | Arquitectura, responsables, dependencias, gates y plan | PASS diseño |

FODA: F: reutilización API sin fork, contratos pequeños, separación de autoridades. D: falta evidencia de modelos, instancia y CI; no hay código. O: aprovechar cómputo ocioso para parches aptos, medir utilidad real. A: sobreingeniería, escasez de perfiles, retrabajo, cambios de API y exposición de datos. Comparación: mantener integración nativa y CI actual es preferible a reconstruir la cola o crear CI propio; el coste-beneficio operativo sigue sin demostrarse.

Confianza de ejecución de W1.T5: 91% estimada por contratos y auditoría disponibles, repositorio íntegramente documental y plan condicionado a evidencia; no se transfiere a implementación. No se han ejecutado benchmarks, pilotos, PoC, servicios ni pruebas funcionales. No se dispone de contador de tokens de esta sesión desglosado por tarea; se reutilizó el contexto del repositorio y no se repitió W0. Decisión: GO de diseño y planificación de W2.T1; NO_GO de operación y de ejecución de tareas sin confianza acreditada.
