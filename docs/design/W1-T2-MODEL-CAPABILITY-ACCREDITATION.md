# W1.T2 — Model Capability & Accreditation Policy

> **Política vigente desde 2026-12-08:** [ajuste CP3 — compatibilidad sin acreditación previa obligatoria](SPECIALIZATION-ROADMAP.md#ajuste-vigente-cp3--compatibilidad-sin-acreditación-previa-obligatoria-2026-12-08). Los requisitos de historial, elección de modelo y bloqueo por falta de acreditación de este documento son históricos para el alcance inicial. Se conservan autorización, compatibilidad, vigencia, revocación, correlación y validación independiente. No se habilita operación hasta el gate CP3-B.


Status: PASS de diseño; NO_GO de acreditación operativa. Responsable: ChatGPT. Fecha: 2026-12-07.
Base: [W1.T1](W1-T1-DISTRIBUTED-TASK-CONTRACT.md), [W0.T1](../audits/W0-T1-AI-HORDE-REUSABILITY-AUDIT.md), [SB1](../../SB1-Foundation.md), commit `6298edabd8c62bf23af0d916c19bb4b1ae823f60`. Este documento especifica la política de admisión por capacidades; prevalece sobre la regla universal de acreditación v1 de W1.T1 exclusivamente en ese punto. No modifica el manifiesto, la frontera de confianza ni la API de Horde.

## Objetivo y límites

Permitir que una tarea verificable aproveche capacidad ociosa solo cuando exista evidencia de aptitud para esa clase, además de compatibilidad técnica y autorización. La unidad inicial sigue siendo un parche textual acotado contra un commit inmutable. Un modelo apto para una función aislada no queda acreditado para un módulo, una refactorización transversal ni decisiones arquitectónicas. No se presupone que descomponer una tarea resuelva su dificultad. No se añade infraestructura, proveedor, agente, piloto ni benchmark.

## Evidencia y registro mínimo

| Nivel | Evidencia aceptable | Efecto |
|---|---|---|
| Declarado | Catálogo, UUID del worker, modelo, funciones, contexto, salida y disponibilidad anunciados por Horde. | Descubrimiento y descarte técnico; nunca acredita aptitud. |
| Acreditado para clase | Resultados previos de tareas ordinarias equivalentes, con aceptación independiente, corpus o identificadores auditables, fecha, denominador completo, configuración conocida y reglas fijadas antes de seleccionar resultados. Puede proceder del propio proyecto fuera de VDC, de otro entorno autorizado o de evaluaciones públicas ya existentes cuando sea demostrable la equivalencia. | Habilita solo la clase y el perfil cubiertos y mientras permanezcan vigentes. |
| Autorizado por intento | Identidad, allowlist, política de datos, versión de perfil y evidencia de procedencia exigida por el proyecto. | Permite el despacho si también supera los restantes filtros; no sustituye la acreditación. |

Un registro de perfil contiene ID/versionado, clase de tarea, lenguaje y herramientas pertinentes, invariantes o dificultad, impacto máximo permitido, modelo y revisión, cuantización/tokenizer/plantilla/runtime/configuración materiales, contexto y salida efectivos, condiciones de privacidad, workers autorizados, evidencia referenciada, n, k, exclusiones motivadas, fecha de aprobación, vigencia y responsable. No se copian datasets privados al catálogo ni se infiere que dos variantes equivalen por nombre o familia. Puede agruparse evidencia de variantes solo cuando la equivalencia relevante esté documentada y aprobada; si no, se conserva separada. Una evaluación pública genérica sirve para preselección, no para admitir tareas si faltan configuración, representatividad o criterios comparables. Los resultados sin verificación independiente no cuentan como éxito.

## Arranque sin dependencia circular

1. El proyecto aporta evidencias históricas ya existentes de tareas equivalentes, aunque se hayan ejecutado fuera de VDC o de Horde.
2. El coordinador comprueba procedencia, configuración y comparabilidad; el proyecto aprueba un perfil únicamente cuando los datos satisfacen su política de riesgo.
3. Si no existen datos suficientes, el perfil permanece NO_ACREDITADO. No se genera tráfico de producción para fabricar su propia acreditación. La tarea queda BLOQUEADA o vuelve al flujo habitual del proyecto, sin fallback automático.
4. Si posteriormente hay evidencia procedente de trabajo ordinario autorizado, se puede reexaminar el perfil sin cambiar el contrato. No se presupone que dicha evidencia vaya a aparecer.

Se elimina la circularidad lógica (la fuente de evidencia no depende de VDC), no la posible escasez real de evidencia. Hoy no se identifica ningún perfil acreditado en el repositorio. La operación sigue en NO_GO.

## Política proporcional

La confianza >85% exigida para ejecutar tareas de desarrollo de VDC es una estimación de ejecución del proyecto y no una tasa universal de éxito de los modelos. No se transforma automáticamente en una política estadística de inferencia. El proyecto debe aprobar antes de admitir un perfil una política de aceptación explícita por clase: evidencia y comparabilidad mínimas, criterio de éxito, regla cuantitativa cuando corresponda, vigencia, impacto máximo, límites de gasto y consecuencias de fallo. No se elige la regla después de observar resultados ni se rebaja por ausencia de workers.

| Clase/impacto | Tratamiento |
|---|---|
| Inicial: parche acotado, reversible, comprobaciones independientes suficientes | Elegible únicamente con política previa, historial comparable, perfil vigente y validación de cada candidato. |
| Cambios que afectan a contratos compartidos o invariantes relevantes | Evidencia específica de esas interacciones y gate de composición; si no están cubiertos por el perfil inicial, no se despachan. |
| Seguridad, autorización crítica, arquitectura o cambios transversales sin criterio independiente suficiente | Fuera del perfil inicial; no se intenta acreditar mediante analogía con parches sencillos. |

Si no existe una política aprobada que justifique un criterio distinto, se mantiene como valor conservador de referencia la regla de W1.T1 para el primer perfil: límite inferior unilateral exacto al 95% de la probabilidad de superar los criterios, estrictamente superior a 0,85, con casos independientes y representativos. Con n éxitos de n, el límite es 0,05^(1/n): 18/18 da aproximadamente 84,67%, 19/19 aproximadamente 85,41%. No son mediciones de modelos; son consecuencias aritméticas del criterio. No se obliga a crear 19 tareas ni se propone un benchmark. Un criterio alternativo exige aprobación previa del proyecto y justificación de riesgo, verificación y coste; sin política o evidencia suficiente, no hay despacho. El denominador incluye todos los casos evaluables predefinidos, fallos semánticos, truncamientos y errores atribuibles al perfil. Interrupciones de infraestructura con causa acreditada se contabilizan aparte para disponibilidad y coste; causa incierta que pueda cambiar el gate bloquea. Reintentos y casos correlacionados no se cuentan como observaciones independientes.

## Revocación y coste

Reevaluar ante cambio material del perfil, deriva, evidencia contradictoria, vencimiento, revocación del worker o cambios en receta/dificultad. Los perfiles no aptos se retiran antes de ofrecer su nueva configuración. Invalidar concesiones afectadas antes de publicación si las garantías ya no son válidas. Las declaraciones de Horde no prueban pesos, runtime ni ociosidad; la disciplina del pool y la política del proyecto son precondiciones. Medir cobertura por perfil, coste por cambio integrado (incluido triage, CI y retrabajo) y plazo, no tokens ni número bruto de workers. Si el coste de acreditar y operar supera el beneficio, excluir ese perfil o clase; no debilitar los criterios.

## Comparación y FODA

| Alternativa | Resultado |
|---|---|
| Despachar por modelo declarado y revisar después | NO_GO: no acredita aptitud, genera retrabajo y riesgo. |
| Acreditación universal rígida sin considerar clase | NO_GO como obligación general permanente: confunde métricas y puede impedir el arranque. |
| Evidencia previa, política por clase, gate conservador por defecto y validación independiente | GO de diseño: conserva seguridad y evita dependencia circular sin nuevas pruebas. |
| Proveedor pago automático o piloto de acreditación | NO_GO: fuera del encargo. |

FODA: F: perfil trazable y reutilización de evidencia, sin cambios upstream. D: evidencia comparable y autorización de configuración pueden faltar. O: incorporar perfiles aptos y aprovechar trabajo ordinario previamente validado. A: sesgo, deriva, escasez y coste de cualificación.

## Aceptación documental

- PASS: separación entre declaración, acreditación y autorización; fuentes externas existentes; política de riesgo; revocación; ausencia de fallback; gate de arranque explícito.
- NO_GO operativo: no se ha aportado corpus ni perfil autorizado, ni medido disponibilidad, calidad o economía. No se han ejecutado pruebas ni enviado solicitudes a Horde.
- Confianza de ejecución de esta tarea de diseño: 92% estimada antes de publicación, basada en W1.T1 versionado, regla de admisión explícita, derivación aritmética y alcance documental; no es una medición ni confianza de un modelo.

Decisión: GO para adoptar la política como diseño; NO_GO para admitir un perfil real hasta contar con evidencia y aprobación.
