# Virtual AI Datacenter — SB1 Foundation

7 de diciembre de 2026 · Alcance revisado · **GO para diseño y evaluación de reutilización**

Construir un framework de computación voluntaria inspirado en SETI@home. Los participantes aportan tiempo ocioso de sus equipos y ejecutan unidades de trabajo completas con modelos locales que caben en su hardware. La red combina la producción de muchos nodos, desde equipos modestos con CPU hasta equipos con GPU compatibles. El MacBook M5 de 32 GB es el equipo disponible para el promotor y un posible nodo de referencia. El alcance del framework incluye equipos de otros participantes.

La primera versión de este informe aplicó al proyecto un criterio de flota disponible que correspondía a un despliegue inmediato. Esa premisa y el NO_GO anterior quedan sustituidos. El nuevo GO autoriza diseñar el contrato de trabajo y seleccionar la base reutilizable. AI Horde con KoboldCpp ya demuestra el patrón para texto. La oportunidad a examinar es extender o reutilizar software existente para proyectos batch verificables, con control del participante y portabilidad entre runtimes. [AI Horde](https://github.com/Haidra-Org/AI-Horde) · [Worker integrado en KoboldCpp](https://koboldcpp.net/docs/features/horde-worker/).

## Antecedentes y plan de evaluación

SETI@home aporta el patrón de dividir trabajo, distribuirlo a equipos voluntarios y reunir resultados. Los antecedentes del encargo citaban BOINC, BUDA, Sporadic y un AI Control Plane. La búsqueda inicial en el directorio, notas e historial accesible y fuentes conectadas no recuperó un diseño anterior adicional. La reevaluación contrasta esos candidatos con proyectos que ya reparten inferencia entre equipos voluntarios. [SETI@home](https://setiathome.berkeley.edu/welcome.php) · [Diseño de BOINC](https://arxiv.org/abs/1903.01699).

Codex es responsable de SB1. Las cifras de confianza corresponden a completar cada tarea documental con fuentes primarias y límites explícitos. El umbral del encargo es superior al 85 %. Se conserva la distribución orientativa del presupuesto.

| Tarea | Dependencias | Criterio de aceptación y valor | Confianza | Presupuesto |
|---|---|---|---:|---:|
| SB1.1 | Alcance corregido | Identificar redes voluntarias, runtimes locales y middleware. Verificar los precedentes más cercanos. | 95 % | 15 % |
| SB1.2 | SB1.1 | Comparar capacidades por tipo de carga y proponer qué reutilizar. | 90 % | 20 % |
| SB1.3 | SB1.2 | Evaluar capacidad, intermitencia, consumo y punto de equilibrio por salida aceptada. | 95 % | 20 % |
| SB1.4 | SB1.2–3 | Identificar fronteras de confianza entre productor, coordinador y equipos particulares. | 95 % | 20 % |
| SB1.5 | SB1.2–4 | Diagramar la arquitectura y justificar la integración propia mínima. | 95 % | 10 % |
| SB1.6 | SB1.2–5 | Evaluar valor personal, profesional y potencial comercial frente a los proyectos existentes. | 90 % | 10 % |
| SB1.7 | SB1.1–6 | Resolver GO o NO_GO y precisar el siguiente paso y su condición de salida. | 95 % | 5 % |

## SB1.1–2 · Estado del arte y reutilización

| Tecnología | Qué cubre | Implicación para el framework |
|---|---|---|
| **AI Horde + KoboldCpp** | Reparte peticiones completas de texto e imagen a workers voluntarios compatibles. KoboldCpp puede donar tiempo del modelo que el propietario ya ha cargado y espera a que cese el uso local para pedir trabajo. El servidor gestiona cola, resultados y créditos no monetarios. KoboldCpp ofrece compilaciones para Apple Silicon y equipos Linux sin CUDA. | Precedente más cercano y primera opción a evaluar para extensión o integración. El hueco a verificar es batch verificable por proyecto, con manifiestos reproducibles y soporte para varios runtimes. Revisar la licencia del servidor si se modifica o redistribuye. [AI Horde](https://github.com/Haidra-Org/AI-Horde) · [Worker de KoboldCpp](https://koboldcpp.net/docs/features/horde-worker/) · [Plataformas de KoboldCpp](https://github.com/LostRuins/koboldcpp) |
| **BOINC / BUDA** | BOINC aporta distribución de trabajo batch, preferencias del voluntario, reintentos y validación configurable. BUDA empaqueta aplicaciones en contenedores y usa inicialmente un validador que acepta una ejecución exitosa como correcta. | Buena base si un proyecto distribuye un entorno controlado y un modelo propio. En macOS, usar GPU en el cliente depende de la app nativa compatible. Los contenedores Linux en Docker Desktop no heredan en general el acceso a Metal. Verificar si un wrapper ligero puede reutilizar un runtime local sin duplicar modelo ni romper la política de uso del equipo. [BOINC](https://arxiv.org/abs/1903.01699) · [BUDA](https://github.com/BOINC/boinc/wiki/BUDA-overview) · [Validador BUDA](https://github.com/BOINC/boinc/wiki/BUDA-implementation#validation-and-assimilation) · [GPU en Docker Desktop](https://docs.docker.com/desktop/features/gpu/) |
| **Sporadic / AIs@home** | Sporadic permite ejecutar workers de un sistema externo bajo preferencias de BOINC. AIs@home demuestra el patrón afín de pilotos BOINC que sirven un modelo a un gateway, con verificación Lean para su trabajo científico. | Sporadic deja el protocolo y la coordinación al sistema externo. AIs@home confirma el patrón y documenta una combinación concreta de modelo, Linux x86-64 y GPUs NVIDIA compatibles, sin acreditar compatibilidad general ni el uso de la API Sporadic. [Sporadic Applications](https://github.com/BOINC/boinc/wiki/Sporadic-Applications) · [AIs@home](https://boinc.aisathome.org/aisathome/about.php) |
| **LocalAI Federation** | Expone un nombre de modelo respaldado por instancias locales o remotas con balanceo, comprobación de salud y failover por petición. | Candidato para grupos de confianza que ya ejecutan LocalAI. La federación de serving documentada no resuelve por sí sola el ciclo de vida de un lote durable en una red voluntaria. [LocalAI Federation](https://localai.io/docs/administration/federation/) |
| **Minions / MLX Node** | Apple documenta lotes en Macs ociosos administrados, con extracción de trabajos y recuperación por watchdog. MLX Node documenta la contribución de equipos Apple Silicon a MLX Network. | Minions aporta evidencia operativa para batch y separación de datos por grupo. MLX Node aporta un precedente directamente centrado en contribución de Macs, con su propio cliente. [Minions](https://arxiv.org/html/2610.12970v1) · [MLX Harness y MLX Node](https://github.com/MLXapp/harness) |
| **llama.cpp / Ollama / MLX** | Runtimes locales. llama.cpp cubre varias clases de CPU y GPU y ofrece cuantización. Ollama ofrece una API local. MLX es una opción nativa para Apple Silicon. | Reutilizar la inferencia. Empezar por un backend y un perfil completo verificable. Establecer qué aporta cada backend adicional antes de soportarlo. [llama.cpp](https://github.com/ggml-org/llama.cpp) · [Ollama](https://docs.ollama.com/api/introduction) · [MLX LM](https://github.com/ml-explore/mlx-lm) |
| **HTCondor / Ray** | HTCondor ofrece políticas y asignación por recursos para pools administrados. Ray Data ofrece un pipeline batch de inferencia. | Alternativas de reutilización cuando el entorno ya esté administrado. No son el punto de partida preferente para captar voluntarios que ya ejecutan modelos locales. [HTCondor](https://htcondor.readthedocs.io/en/lts/admin-manual/ep-policy-configuration.html) · [Ray Data](https://docs.ray.io/en/latest/data/batch-inference.html) |
| **EXO / Petals / Flower** | EXO y Petals permiten repartir un modelo compatible entre equipos en determinados entornos. Flower agrega actualizaciones de aprendizaje sobre datos que permanecen distribuidos. | Soluciones para cargas distintas. El caso base reparte trabajos independientes con modelos completos. [EXO](https://github.com/exo-explore/exo) · [Petals](https://github.com/bigscience-workshop/petals) · [Flower](https://flower.ai/docs/framework/main/en/tutorial-series-what-is-federated-learning.html) |

## SB1.3 · Viabilidad técnica, operativa y económica

- **Batch como entrada.** Clasificar o extraer campos de textos públicos por fragmento permite aplazar la entrega, reintentar cada unidad y verificar con un conjunto etiquetado. Un equipo con un modelo pequeño aporta trabajo si cumple la calidad mínima del proyecto. Los trabajos largos o con mucha transferencia pueden reservarse para nodos de mayor capacidad.
- **Modelos distintos.** Un perfil puede exigir modelo, pesos, tokenizer, plantilla y configuración identificables. Si admite variantes, cada una debe superar la misma validación para esa carga. Un clasificador puede admitir variantes calificadas. Un índice vectorial normalmente exige conservar un espacio de embeddings común para corpus y consultas. Registrar el perfil y backend de cada salida permite rastrear cambios de calidad.
- **Inferencia interactiva.** Cada réplica puede servir una petición completa. Salir de la sesión, ponerse en reposo o volver a usar el modelo local puede interrumpir una petición. La red voluntaria puede ofrecer servicio de mejor esfuerzo. Un SLA requiere capacidad reservada y evidencia de latencia, cobertura y recuperación.
- **Entrenamiento.** Un barrido de parámetros con tareas independientes podría mapearse a lotes. La sincronización de gradientes y la partición de modelos introducen dependencias simultáneas y comunicación entre nodos. Con capacidad oportunista se priorizan cargas que toleran perder cualquier intento. [PyTorch DDP](https://docs.pytorch.org/docs/stable/generated/torch.nn.parallel.DistributedDataParallel.html) · [MLX distribuido](https://ml-explore.github.io/mlx/build/html/usage/distributed.html).
- **Operación.** Publicar límites de memoria, backend, contexto y disponibilidad elegida. El agente debe respetar pausa manual, prioridad del dueño, límite de energía y ventanas autorizadas. Preferir pesos ya cargados o cacheados con permiso y trabajo acotado al tiempo de disponibilidad. Recuperar trabajos mediante concesiones con vencimiento y limitar reintentos. Separar la cola por compatibilidad para que el tamaño total de la red no oculte escasez en un perfil concreto. [KoboldCpp](https://koboldcpp.net/docs/features/horde-worker/) · [Recuperación en Minions](https://arxiv.org/html/2610.12970v1).

**Producción útil.** Para cada clase de nodos, sumar `horas disponibles y compatibles × registros/h × fracción completada, validada y dentro del plazo`. La red se dimensiona por clase de capacidad y perfil de modelo, no por el número total de inscritos. Como comprobación aritmética, 50 nodos idénticos al 25 % de disponibilidad, con el 80 % de su trabajo útil, equivalen en promedio a 10 nodos continuos para ese perfil. El ejemplo no estima latencia, colas ni capacidad de una red real.

**Punto de equilibrio.** Comparar el coste por salida aceptada a igual calidad y plazo. El coste voluntario incluye coordinación y soporte, almacenamiento y tráfico, energía incremental, desgaste y gasto de intentos fallidos y verificaciones. La contabilidad del operador debe distinguir su gasto del soportado por los participantes y evitar contar dos veces incentivos y costes transferidos. En un periodo con `N` salidas, el coste fijo máximo de la red es `N × coste unitario de la alternativa − costes variables de la red` cuando los costes son comparables y no hay dobles imputaciones. Una donación de tiempo baja el gasto directo de quien pide el trabajo, pero no elimina el coste de energía ni el de operación. AI Horde documenta justamente esa separación entre cómputo donado y gastos de infraestructura cubiertos con donaciones. Bajo este alcance, un escenario de ahorro para un único Mac carece de valor como estimación de la red. [Modelo operativo de AI Horde](https://github.com/Haidra-Org/AI-Horde) · [Ejemplo de alternativa batch gestionada](https://developers.openai.com/api/docs/guides/batch).

## SB1.4 · Seguridad y corrección

| Riesgo | Control mínimo |
|---|---|
| Ejecución de código en equipos de terceros | El agente admite operaciones tipadas y runtimes previamente autorizados. El trabajo trae datos y parámetros dentro de límites, sin comandos remotos, dependencias arbitrarias ni acceso a archivos del usuario. Aislar el proceso, limitar memoria, contexto, concurrencia, destino de red y tiempo de ejecución. [NIST SP 800-190](https://csrc.nist.gov/pubs/sp/800/190/final) |
| Abuso de identidad y agotamiento de recursos | Alta y revocación por trabajador y productor, credenciales acotadas, TLS, autorización por cada proyecto, cuotas y acceso a artefactos restringido al intento. Los workers solicitan trabajo mediante conexiones salientes. Un nodo autenticado puede devolver resultados erróneos. |
| Pérdida de confidencialidad | La red abierta admite solo datos, pesos e instrucciones autorizados para procesamiento por terceros. El operador de un nodo puede observar las entradas que ejecuta. Los datos restringidos requieren un grupo con autorización explícita y una evaluación de su aislamiento. [Política de visibilidad de AIs@home](https://boinc.aisathome.org/aisathome/about.php) · [Perímetros de Minions](https://arxiv.org/html/2610.12970v1) |
| Resultados fabricados, incorrectos o incompatibles | Validar esquema, tamaño y procedencia, fijar versiones del perfil y aplicar muestras de referencia, tolerancias o verificadores independientes según el trabajo. Comparar por calidad funcional cuando el resultado no sea determinista. Un hash acredita integridad de bytes. Un voto o una firma no acreditan calidad. [Validación en BOINC](https://arxiv.org/abs/1903.01699) |
| Duplicados y fallos durante la publicación | Identificar trabajo e intento por separado. Asignar una concesión con vencimiento y generación. Guardar la salida completa en staging, validarla y publicar un único puntero con transacción y restricción de unicidad. Rechazar commits de intentos vencidos y limpiar artefactos huérfanos. [Transacciones PostgreSQL](https://www.postgresql.org/docs/current/tutorial-transactions.html) |

## SB1.5 · Arquitectura mínima

```mermaid
flowchart LR
    A[Proyecto publica lote y perfil] --> B[Cola y catálogo de capacidades]
    C[Agente voluntario] -->|Solicita trabajo compatible| B
    B -->|Unidad y concesión| C
    C -->|Inferencia local| D[Modelo autorizado en CPU o GPU]
    D -->|Salida| C
    C -->|Entrega por intento| E[Validación independiente]
    E --> F[Resultados publicados por proyecto]
```

```mermaid
sequenceDiagram
    participant O as Propietario y agente
    participant C as Coordinador
    participant R as Runtime local
    participant V as Validador
    O->>C: Solicita unidad según modelo y límites
    C-->>O: Unidad, perfil y concesión
    O->>R: Ejecuta con modelo completo
    alt Termina a tiempo
        R-->>O: Resultado
        O->>V: Resultado e identificador del intento
        V->>C: Publica si sigue vigente y pasa los controles
    else El dueño retoma el equipo o el nodo se desconecta
        C->>C: Vence concesión y vuelve a encolar
    end
```

**Capas a reutilizar.** Usar inicialmente un solo coordinador. Evaluar primero la cola y el worker de AI Horde para texto, y BOINC si la carga encaja mejor como lote empaquetado. Reutilizar un runtime nativo como KoboldCpp, llama.cpp u Ollama y un mecanismo de almacenamiento y transacciones existente. Para varias comunidades, extender más adelante la admisión por proyecto o intercambiar lotes entre coordinadores con reglas explícitas de confianza y cuota, si aparece esa necesidad.

**Integración propia candidata.** Definir el manifiesto del trabajo y el perfil compatible. Adaptar el runtime solo donde el worker existente no permita anunciar ese perfil, proteger el uso local o devolver la evidencia que exige el validador. El manifiesto identifica tarea y procedencia, versión de modelo, límites, plazo, formato y validación. Comenzar con un proyecto, un perfil y un adaptador como máximo. Esa primera combinación valida si hay una extensión útil antes de añadir otro backend, un plano de control general o federación entre coordinadores.

## SB1.6 · Valor personal, comercial y profesional

**Personal y comunitario.** Un operador puede aportar trabajo útil desde un equipo que ya tiene, con prioridad para su uso personal. Un proyecto puede reunir contribuciones de muchos equipos modestos, aunque necesita demanda divisible, perfiles alcanzables y una comunidad con motivo para participar. Los créditos de AI Horde y el propósito científico de AIs@home ilustran incentivos existentes. [AI Horde](https://github.com/Haidra-Org/AI-Horde) · [AIs@home](https://boinc.aisathome.org/aisathome/about.php).

**Solapamiento con AI Horde.** Su servicio comunitario gratuito ya ofrece cola asíncrona, selección de modelos y workers, e integración de backends compatibles con OpenAI para chat. El servidor tiene código disponible bajo AGPL. Compartir modelos locales, admitir varios runtimes y autohospedar un coordinador son capacidades reutilizables con poco valor diferencial por sí mismas. Los filtros de workers tampoco equivalen a que todo el flujo de datos quede dentro de una infraestructura bajo control del cliente. [Servidor AI Horde](https://github.com/Haidra-Org/AI-Horde) · [Selección de modelos y workers](https://haidra-org.github.io/AI-Horde/how-to/send_text_generation_requests/#restrict-the-workers).

**Hipótesis comercial.** Un comprador plausible es el responsable de TI o de operaciones de una organización con varios equipos ya administrados, lotes recurrentes que pueden esperar y una razón para procesar con infraestructura autorizada. Un caso sería clasificar y extraer campos de documentación interna cada semana. El valor vendible sería entregar ese lote con trazabilidad de datos, modelo y resultados, reintentos, revisión de excepciones y métricas de coste y calidad. El cliente podría pagar por integrar y operar ese flujo en un pool privado. Esa modalidad conserva el cómputo oportunista, pero atiende a un comprador distinto de una red abierta de voluntarios.

**Criterio comercial.** NO_GO para construir un competidor horizontal de AI Horde. Solo merece acotar la oportunidad privada si aparece una organización que identifique un lote, su coste o demora actual, qué equipos están autorizados y quién tiene presupuesto para pagar. Comparar a igual calidad, privacidad y plazo contra la solución actual, un equipo dedicado, LocalAI con el flujo existente y una API batch si se permite usarla. Contabilizar soporte, energía, control de accesos y reprocesado por salida aceptada, y buscar disposición a pagar por la mejora. El precedente de Minions acredita utilidad operativa dentro de una flota establecida, sin acreditar demanda externa por este producto. [LocalAI Federation](https://localai.io/docs/administration/federation/) · [OpenAI Batch](https://developers.openai.com/api/docs/guides/batch) · [Minions](https://machinelearning.apple.com/research/distributed-gpu-cloud).

**Profesional.** El trabajo ejercita interoperabilidad de runtimes, backpressure, planificación por capacidades, integridad de resultados, gobernanza de cómputo y economía unitaria. El informe y el contrato posterior sirven como evidencia de diseño. La experiencia operativa exigiría datos de funcionamiento.

| Fortalezas | Debilidades |
|---|---|
| Precedentes que ya funcionan. Equipos que conservan el control local. Unidades independientes que facilitan reintentos. | Calidad variable, fragmentación de modelos y backends, necesidad de validación y masa crítica por perfil. |

| Oportunidades | Amenazas |
|---|---|
| Proyectos comunitarios o de ciencia abierta con lotes verificables. Extender una base existente y aportar interoperabilidad. | Solapamiento fuerte con AI Horde y BOINC. Abuso, costes de moderación y operación, demanda irregular y concentración de nodos en pocos perfiles. |

## SB1.7 · Decision Gate y siguiente fase

| Pregunta | Resultado |
|---|---|
| ¿Hay evidencia de que equipos voluntarios pueden ejecutar modelos locales y devolver peticiones completas? | Sí. AI Horde con KoboldCpp y AIs@home lo demuestran en alcances específicos. |
| ¿Se puede investigar una extensión sin construir un stack completo ni comprar hardware? | Sí. Hay candidatos de reutilización y un caso inicial que puede especificarse con fuentes y datos públicos. |
| ¿Se ha demostrado una ventaja de producto, una economía sostenible o la disponibilidad de un pool propio? | Pendiente. Son preguntas para una decisión posterior de construcción y operación. |

**GO para especificar y decidir reutilización.** El criterio técnico anterior permite delimitar un caso de uso. La evaluación comercial da **NO_GO** a construir una plataforma generalista independiente. Cualquier inversión de producto depende de identificar un comprador y un flujo que la base reutilizada pueda mejorar de forma medible.

1. **Elegir una carga.** Definir un lote de clasificación o extracción sobre texto público, su perfil de modelo, datos permitidos, salida, tolerancia y criterio de calidad. Se acepta si hay una forma externa de decidir si una respuesta es válida y se pueden expresar los requisitos sin conocer una marca de hardware.
2. **Contrastar dos bases.** Mapear el contrato al flujo de AI Horde con KoboldCpp y al de BOINC, identificando capacidades de serie, cambios imprescindibles, compatibilidad del agente con el runtime local y obligaciones de licencia. Se acepta con una matriz trazable a documentación y una sola opción inicial, incluida la posibilidad de usar un producto ya existente.
3. **Delimitar la aportación.** Si queda un requisito valioso sin cubrir, formular una extensión mínima, quién la usaría y cómo se comprobarían reintentos, calidad y coste por resultado. Se acepta con un caso de uso y un criterio reproducible. Una fase posterior de implementación o prueba requeriría su propio encargo. Si la configuración de una herramienta existente cubre la carga, reutilizarla y cerrar el desarrollo de un framework propio para ese caso.

## Eficiencia y consumo de recursos

**Avance global** `███████` 7/7. La reevaluación reutilizó las fuentes de SB1 y profundizó en alternativas directamente comparables. Alcance documental, sin implementación ni benchmarks nuevos.

| Tarea | Avance | Asignado | Real por línea | Desviación | Valor obtenido |
|---|---|---:|---|---|---|
| SB1.1 | `██████████` 100 % | 15 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | Precedente directo AI Horde y comparación con otras redes. |
| SB1.2 | `██████████` 100 % | 20 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | Orden de reutilización y distinción entre reparto de trabajos y partición de modelos. |
| SB1.3 | `██████████` 100 % | 20 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | Criterios de rendimiento y economía por salida aceptada en una red voluntaria. |
| SB1.4 | `██████████` 100 % | 20 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | Protección del participante, perímetro de datos y recuperación idempotente. |
| SB1.5 | `██████████` 100 % | 10 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | Contrato de unidad y arquitecturas de ejecución y recuperación. |
| SB1.6 | `██████████` 100 % | 10 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | Potencial comunitario y profesional, competencia y riesgo de duplicación. |
| SB1.7 | `██████████` 100 % | 5 % | `NOT_MEASURABLE` | `NOT_MEASURABLE` | GO para diseño y selección de base, con una condición de cierre identificable. |

La telemetría se registra por sesión. Las consultas y la revisión cubrieron varias líneas a la vez. La ejecución inicial de SB1 registró 71.951 tokens nuevos y 1.062.016 leídos de caché, con 95 % restante en la ventana de 5 h y 78 % semanal. El ajuste de alcance se mide por separado.

**Telemetría de la reevaluación.** En el intervalo registrado, el saldo pasó del 93 % al 90 % en 5 h y del 78 % al 77 % semanal. El consumo observado fue de 3 y 1 puntos porcentuales, dentro de la estimación de 4 y 1. El registro agregado indica 206.112 tokens nuevos y 2.959.616 leídos de caché. Los reinicios se sitúan a las 15:12 del 7 de diciembre y a las 08:38 del 10 de diciembre, hora de Madrid.

### Retrospectiva

- La lectura desde caché dominó el contador agregado. Se concentró la comprobación nueva en los precedentes de voluntarios que ya ejecutan modelos locales.
- La primera consulta de uso dentro del sandbox no pudo abrir el panel del CLI. La medición autorizada recuperó ambos saldos y permitió registrar el intervalo.
- Distinguir al inicio el equipo de evaluación del hardware de los participantes evita aplicar al diseño del framework los criterios de un despliegue inmediato.

### Evaluación comercial frente a AI Horde

El intervalo registrado consumió 16.376 tokens nuevos y leyó 601.984 de caché. Los saldos pasaron del 89 % al 88 % en 5 h y se mantuvieron en el 77 % semanal. El consumo observado quedó dentro de la estimación de hasta 2 y 1 puntos porcentuales, respectivamente.

- La lectura desde caché dominó el contador agregado. Se reutilizaron los antecedentes técnicos de SB1.
- La referencia de la API de AI Horde confirmó controles más precisos que la descripción general del repositorio. La búsqueda amplia inicial aportó varios resultados duplicados.
- Para valorar una diferencia de producto conviene verificar las capacidades expuestas por la API rival y compararlas con el resultado que pagaría el comprador. Lección candidata con puntuación 14.
