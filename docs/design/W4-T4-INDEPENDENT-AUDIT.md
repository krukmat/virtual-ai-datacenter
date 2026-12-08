# W4.T4 — Auditoría independiente de validación y publicación

Fecha: 2026-12-08. Responsable: ChatGPT. Base auditada: `d56d12e972b0f38008200859f982e650e6ef2109`.
**Resultado: NEEDS_CHANGES. NO_GO para cerrar W4.T4, abrir W5.T1 o activar operación.**
Se conserva el cierre histórico W4.T3 y el alcance sintético certificado de W4.T2. No se repiten sus gates ni se amplía la arquitectura.

## Alcance, método y evidencia

Revisión estática independiente del diff W4.T3 desde `6566949`, contratos W1.T1–T5, entradas de admisión, snapshots, perfiles, staging, publicación, validación, composición, persistencia y pruebas focales. Se contrastó la evidencia previa del run [48032513577](https://github.com/krukmat/virtual-ai-datacenter/actions/runs/48032513577) y el cierre de W4.T3. La suite Go y la revalidación criptográfica 8/8 son resultados reportados por Codex, no ejecuciones nuevas de esta auditoría. El entorno del auditor tiene Go 1.23.2 Linux AMD64, sin gh ni Docker disponibles; no reproduce el toolchain Go 1.26.5/APFS. No se ejecutó código de candidatos, workflows, benchmarks ni inferencia. Las conclusiones negativas se sustentan en rutas de código y contratos, no en un resultado de test inventado.

| Área | Resultado de revisión estática |
| --- | --- |
| Autenticación | Conforme en frontera de host confiable: [VerifyEvidence](../../internal/validation/verify.go#L62) verifica bytes exactos, identidad GitHub, commit, run, intento y tiempos; VerifiedReport mantiene campos privados y copias defensivas. El binario gh, PATH, cuenta y política de workflow deben ser confiables. |
| Publicación | Conforme en estructura: [PublishCandidate](../../internal/store/publication.go#L56) requiere evidencia autenticada, coteja staging y confirma estado, referencia, salida e historia juntos. Un replay histórico no equivale a autorización de consumo. |
| Recuperación e invalidación | Pruebas existentes cubren reapertura, confirmación incierta, cancelación, sustitución y revocación antes de aceptar. El gate conjunto es una consulta de vigencia, no una autorización permanente de merge. |
| Aislamiento | CI sintético ejecutado en VM hospedada con Docker restringido y firma separada. No acredita proyectos privados ni seguridad universal. |
| Integración y presupuesto | NEEDS_CHANGES por A01–A03. |

## Hallazgos bloqueantes

### A01 — Incompatibilidad de valores de aceptación (defecto estático confirmado)

[validAdmissionManifest](../../internal/store/admission.go#L178-L197) aplica validID a ExpectedResult, y [validID](../../internal/store/store.go#L313) exige igualdad con strings.TrimSpace. [SyntheticChecks](../../internal/validation/runner.go#L34-L41) exige los resultados exactos "answer\n" y "baseline\n". Estos valores fallan admisión; si se recortan para satisfacer admisión, Execute rechaza la lista por no coincidir con la receta. Los fixtures de publicación reutilizan newAdmissionFixture, que usa [test/pass](../../internal/store/admission_test.go#L165), y simulan gh, por lo que no detectan el conflicto.

Cierre: separar validación de identificador de validación de valor esperado. Preservar bytes exactos UTF-8 no vacíos y semántica reservada de fallo según verificador; no recortar ni flexibilizar IDs. Añadir regresión con SyntheticChecks reales atravesando AdmitAndReserve, sin aceptar valor inválido. Confianza preliminar de corrección: 97 %, por contradicción directa de predicados y cambio local.

### A02 — Autorización y presupuesto de ejecución CI (garantía pendiente)

[decideValidation](../../internal/store/publication.go#L157) y [allowsValidation](../../internal/store/publication.go#L224) comprueban presupuesto al recibir evidencia; cuentan decisiones negativas previas y admiten otra solo tras FAIL_INFRA. No existe registro de reserva anterior al CI ni consumidor que ligue a una reserva el run y el intento. El workflow actual solo recibe fixtures incorporados. Esto no es una demostración de exceso de gasto real: es ausencia de control anterior al efecto, y no basta para certificar el flujo integrado con presupuesto acotado y solicitud previamente autorizada de W1.T1/T4.

Cierre: usar el almacén y presupuesto existentes para fijar solicitud de validación y consumir su cupo antes del efecto externo, correlacionar run/intento bajo la identidad aprobada, excluir reservas concurrentes o vencidas, recuperar sin abrir otro cupo ambiguo. Sin implementar nuevo servicio de CI, transferencia privada o infraestructura. Confirmar que no hay efecto ante presupuesto agotado; una interrupción sin diagnóstico no permite repetir como fallo de infraestructura. Definir cierre explícito/replanificación ante rechazo funcional e inconcluso según W1.T3; no confundir VALIDANDO con autorización de reintento. Confianza de diseño 90 % por mecanismo transaccional y contrato ya disponibles; confianza de implementación debe ratificarse con toolchain y pruebas, NE actualmente.

### A03 — Derivación del árbol compuesto y evidencia autenticada (garantía pendiente)

[CheckComposition](../../internal/store/composition.go#L13-L54) coteja cada miembro con la publicación vigente y el gate de integración. [prepareSource/checkComposedTree](../../internal/validation/runner.go#L156-L191) aplican el diff agregado y comparan su árbol con el commit solicitado; no comprueban por sí mismos que ese diff sea el resultado de componer los parches referenciados. El proyecto conserva resolución de conflictos y merge: no se afirma que un usuario no autorizado pueda fabricar una solicitud aprobada. Falta, dentro del caso sintético acotado, una evidencia de que los miembros exactos originaron el árbol que recibe el PASS. W4.T3 reconoce además que no hay PASS atestado del nuevo contrato conjunto.

Cierre: para la receta sintética sin conflictos, reconstruir o cotejar la composición a partir de los bytes de los miembros con sus digests, orden y base fijados; rechazar un agregado/commit distinto aunque sus checks pasen. Mantener fuera de VDC la resolución de conflictos y el merge del consumidor. Ejecutar dentro del gate de aceptación ordinario un caso conjunto positivo con el nuevo contrato y atestación real, además del caso negativo existente. Usar solo datos sintéticos públicos. Confianza de diseño 91 %, por pruebas Git y atestación existentes; ejecución del gate remoto NE hasta fijar contrato y entorno.

## Observaciones no bloqueantes dentro del alcance actual

- RevokeProfile y currentPublication deben tener semántica explícita para resultados ya aceptados: revocar capacidad futura no implica automáticamente invalidar un parche independientemente validado; si la revocación retira la confianza en el resultado, retirar la salida e invalidar dependientes antes de consumo. No introducir una regla de invalidación indiscriminada sin política de proyecto.
- MaxInferenceTokens se debita como salida máxima y el presupuesto de replanificación se aporta por manifiesto; antes de activación aclarar contabilidad de entrada, salida y presupuesto de lote entre revisiones. No se acredita coste real por el gate local.
- El almacén completo de 64 MiB, el CI de un solo archivo, el host confiable y la retención de artefactos de siete días son límites explícitos. El informe firmado y las referencias se conservan localmente, pero la política de retención de la evidencia criptográfica debe quedar fijada para una futura operación.
- No se ha certificado durabilidad ante pérdida eléctrica, aislamiento absoluto de Docker, workers reales, acreditación efectiva ni coste-beneficio.

## Reanudación y aceptación

Reabrir solo las correcciones focales de W4.T4, no W4.T2 completa. Responsable de implementación: Codex; auditoría de cierre: ChatGPT. A01 y diseño de A02/A03 pueden avanzar con archivos exclusivos y contratos fijados; integrar cambios del almacén en serie. No iniciar ejecución de subtareas sin confianza estrictamente >85 % justificada. Las pruebas ordinarias de aceptación de las correcciones son parte de la tarea, no un piloto adicional.

Gate: A01 con receta real admitida; A02 con reserva, correlación, presupuesto y recuperación verificados, cero efecto no autorizado; A03 con composición exacta, discrepancia rechazada y PASS auténtico nuevo. Revisión final de diff y suite de regresión. Solo después, PASS W4.T4 y reevaluación W5.T1. W5.T2 mantiene autorización expresa y sus precondiciones. No crear infraestructura, agentes nuevos, fallback o tráfico Horde real.

## FODA y progreso

| Fortalezas | Debilidades | Oportunidades | Amenazas |
| --- | --- | --- | --- |
| Contratos versionados, CI real sintético, publicación atómica y frontera de autenticación. | Incompatibilidad entre recetas y admisión, presupuesto CI anterior al efecto pendiente, derivación de composición sin evidencia suficiente. | Cerrar las garantías con mecanismos existentes y reducir retrabajo de la certificación. | Falso PASS por pruebas desacopladas, gasto no reservado, aceptación de composición no correspondiente. |

Auditoría estática ejecutada 4/4 áreas de trabajo (contratos, autenticación/publicación, recuperación/presupuesto, composición/evidencias); gate de corrección 0/3. Confianza de ejecución de revisión estática estimada 93 % por disponibilidad del código y contratos; no equivale a confianza de ejecución del gate. Proyecto 17/21 (81,0 %), implementación 11/15 (73,3 %), W4 3/4 (75 %). No se suma una tarea por haber publicado un informe negativo.

**GO para corrección focal; NO_GO para cerrar W4.T4 y avanzar W5.T1. NO_GO operativo.**
