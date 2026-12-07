# W2.T1 — Decisión tecnológica

8 de diciembre de 2026 · Base `3a866f669906f472325c388f97fab638ccbaf4e9` · [Roadmap aprobado](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md)

## Decisión

Adoptar **Go 1.26 y su biblioteca estándar** para una biblioteca de coordinación VDC. Un módulo de Go en la raíz y un paquete interno de contratos son suficientes para la primera entrega. La directiva `go 1.26.0` declara el mínimo y la verificación local usa `go1.26.5` en macOS ARM64. Usar `gofmt`, `go vet` y `testing` evita una segunda cadena de herramientas. Los contratos son tipos Go y el modelo devuelve un objeto JSON según W1. El formato de transporte y el almacenamiento se concretarán en las tareas que los consuman. [Biblioteca estándar](https://pkg.go.dev/std) · [Referencia de módulos](https://go.dev/ref/mod) · [Ciclo de soporte de Go](https://go.dev/doc/devel/release#policy)

| Alternativa | Reutilización, simplicidad y mantenimiento | Rendimiento y portabilidad |
| --- | --- | --- |
| **Go y biblioteca estándar** | Módulos, HTTP, JSON, tiempo, hashes y pruebas disponibles en la misma distribución. Los tipos y el compilador detectan desajustes al componer paquetes. | Compilación nativa para las plataformas objetivo y sin C para esta base. El cliente HTTP estándar ofrece reutilización de conexiones cuando se implemente el adaptador. |
| Python y biblioteca estándar | Instalación y prototipado ligeros, con HTTP, JSON y pruebas integradas. La comprobación estática de anotaciones requeriría una herramienta adicional. | Portátil con intérprete instalado. La coordinación por I/O admite este stack y su rendimiento con la carga de VDC sigue sin medir. |
| TypeScript sobre Node.js | Tipos estáticos y buen soporte de HTTP/JSON. Compilador y runtime añaden versiones que coordinar. | I/O asíncrona y runtime multiplataforma. El coste adicional de toolchain aporta poco con el alcance actual. |

Go reduce la carga de herramientas manteniendo contratos estáticos. La latencia prevista depende de la cola, la inferencia y el CI externo. La decisión se apoya en coste de integración y distribución, sin atribuir ganancias de rendimiento medidas a VDC. El CI del proyecto valida los parches y el proyecto controla el merge. La versión, runtime y plataforma de cada worker pertenecen a su perfil y son independientes del runtime de VDC.

## Fronteras

- El contrato de tarea pertenece a VDC. La base representa identidad, manifiesto, estados de revisión y propuesta de parche. Los límites de política y las garantías de inmutabilidad requieren validación al admitir y resolver tareas.
- W2.T2 poseerá el mapeo de submit, status, cancel, errores y `operation_key`. La revisión upstream de referencia sigue siendo `f2e60fafd2cf503137240f6f436d2f8f122f540d`. VDC reutiliza el matching y las colas de Horde por API y conserva su identidad de tarea y sus estados. [Contrato W1.T1](W1-T1-DISTRIBUTED-TASK-CONTRACT.md#correspondencia-con-la-api-nativa-de-ai-horde) · [API nativa fijada](https://github.com/Haidra-Org/AI-Horde/blob/f2e60fafd2cf503137240f6f436d2f8f122f540d/docs/reference/chat_requests.md)
- La elección de persistencia transaccional corresponde a W3.T1 y la interfaz con el CI existente a W4.T2. Las interfaces se introducirán cuando tengan un consumidor concreto.

## Gate previo a la implementación

La confianza indica la probabilidad estimada de completar y verificar cada subtarea según su alcance. Es un juicio de ejecución y tiene un umbral estrictamente superior al 85 %.

| Subtarea | Confianza | Evidencia previa | Decisión |
| --- | --- | --- | --- |
| Decisión de stack | 95 % | Repositorio documental, W0 y W1 disponibles, comparación de tres opciones y soporte oficial de Go. | **GO** |
| Módulo, contratos y README | 94 % | `go version` y `go tool compile -V` confirmaron Go 1.26.5. W1 fija los campos de alto nivel del manifiesto, los estados y la forma de la propuesta JSON. El paquete se puede compilar localmente. | **GO** |
| Validación de base y publicación | 93 % | Toolchain disponible, repositorio limpio en la base fijada, credenciales de GitHub activas y tests acotados de los contratos. La portabilidad se comprueba por compilación cruzada y la ejecución de tests se verifica en el host. | **GO** |
| Funcionalidad operativa de W2.T2 en adelante | NE | Faltan las evidencias de implementación y de activación que exige el roadmap. | **NO_GO** en W2.T1. Reseleccionar alcance y verificar los prerrequisitos de cada tarea al abrirla. |

## FODA

| Fortalezas | Oportunidades | Debilidades | Amenazas |
| --- | --- | --- | --- |
| Toolchain unificado, tipos estáticos, API nativa fijada y biblioteca estándar. | Entregar un coordinador portable que use la inferencia de Horde y el CI del proyecto. | Base local sin evidencia de carga ni ejecución en otros SO. El chequeo estático solo cubre la forma de los tipos. | Deriva de API, pérdida de soporte de la rama de Go y expansión prematura de infraestructura. |

## Primer hito

`██░░░ 2/5` Base `3a866f66` confirmada y decisión registrada. El siguiente hito es compilar el paquete de contratos en `framework/foundation`, seguido de validación y publicación. Presupuesto en el gate según `agent-usage.py` con 93 % restante en 5 h (04:14) y 50 % semanal (10 de diciembre, 08:38), hora de Madrid.
