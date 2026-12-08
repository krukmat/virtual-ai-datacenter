# W4.T3 · Publicación transaccional y gate de composición

Base de ejecución `6566949` en `main`. **NO_GO operativo.**

## Ficha de ejecución

- Clase `code`, tarea grande por el trabajo paralelo, el gate integrado y la publicación directa.
- Fin verificable con una publicación durable por revisión, rechazo de evidencias o revisiones no vigentes, prueba del gate conjunto, documentación y verificación de `origin/main`.
- Estimación inicial de 4,50 M tokens y 68 llamadas, reestimada al integrar las dos líneas y al preparar el cierre. Última previsión de 8,50 M tokens y 120 llamadas, con tope de 17,00 M. Confianza reestimada del 95 % tras probar staging y verificación con Go 1.26.5 en APFS.
- Incertidumbres principales: semántica de la cancelación tras staging, compatibilidad del estado existente, reproducción de la evidencia criptográfica de W4.T2 y vinculación del árbol compuesto.
- Lectura acotada a los contratos de W1.T1/T3/T4, los resultados W4.T1-B y W4.T2, el historial y las primitivas de snapshot, staging y verificación.

## Contratos y propiedad

| Línea | Predecesor directo | Propiedad y criterio de salida |
| --- | --- | --- |
| W4.T3-A, 92 % | W4.T1-B y contrato común | `internal/store/publication*.go`. El staging y las transacciones existentes sostienen la aceptación, el historial y la referencia durable del parche. |
| W4.T3-B, 93 % | W4.T2 y contrato común | `internal/validation/` y la identidad de concesión compartida. La verificación certificada se reutiliza para sellar los bytes autenticados y fijar el conjunto y el commit de composición. |
| Gate W4.T3 | A y B | Integración serial del almacén, pruebas de ambas líneas y de consumo del conjunto publicado. |
| W4.T4 | Gate W4.T3 | Auditoría independiente de seguridad, contratos y evidencia por ChatGPT, según la asignación del plan. |
| W5.T1 | W4.T4 y entorno autorizado | Certificación funcional del flujo integrado. W5.T2 y W5.T3 conservan sus gates operativos. |

El contrato común se fijó antes de abrir A y B. La identidad compartida conserva su representación JSON. La entrega a publicación requiere un informe opaco emitido por el verificador con la solicitud aprobada y los bytes autenticados. El gate de composición recibe una solicitud aprobada que identifica un commit, una versión de plan y una secuencia exacta de referencias de candidato, parche, informe y contrato. El integrador es el único escritor de los archivos comunes de estado, historial, cancelación y composición en el almacén.

Inicio con 49 % de 5 h (14:50) y 32 % semanal (10 de diciembre, 08:38), hora de Madrid. Gate de apertura de las líneas con 47 % y 31 % restantes. La cuenta comparte estos saldos.

## Evidencia y reproducción

| Comprobación | Evidencia |
| --- | --- |
| Aceptación y reapertura | La misma confirmación fija el informe autenticado, el estado aceptado y la salida `patch` con su contrato. El duplicado exacto recupera la publicación histórica. Conflictos y veredictos negativos quedan en el historial. |
| Vigencia y concurrencia | Se comprueban revisión, generación, perfil, snapshot, dependencias, receta y plazo UTC. La sustitución concurrente excluye al publicador mientras el almacén está ocupado. La cancelación después del staging conserva el cierre nativo y bloquea la aceptación. |
| Presupuesto | Solo un fallo de infraestructura permite otra validación del mismo candidato, dentro de `MaxValidations` y de la ventana autorizada. |
| Composición | El verificador fija el orden, los miembros exactos, el plan, el commit y la receta. Git coteja el árbol efectivo antes de extraer la fuente sintética. El almacén rechaza un FAIL, una referencia distinta, el vencimiento y el miembro obsoleto. La prueba integrada también resuelve un parche publicado como dependencia e invalida al dependiente en la sustitución. |

Gate integrado `████ 4/4`: contrato y apertura, A, B y verificación conjunta. Pasaron los siguientes comandos desde la raíz con Go 1.26.5 y el almacén local sobre APFS.

```sh
export GOTOOLCHAIN=local GOPROXY=off
go test -race -count=1 -timeout=90s ./...
go build ./...
go vet ./...
go mod tidy -diff
gofmt -l cmd internal
git diff --check
git diff --cached --check
```

Las pruebas nuevas simulan la respuesta de `gh` en la frontera de autenticación. El verificador actualizado reprodujo los ocho grupos firmados de W4.T2 con el run `48032513577`, intento `1`, commit `29f645f`, incluido el fallo funcional de dos parches aprobados por separado. [Reproducción de la evidencia firmada](W4-T2-ISOLATED-VALIDATION.md#reproducción)

El proyecto aporta la solicitud aprobada y conserva la resolución de conflictos, la inclusión de los candidatos y la autoridad de merge. La prueba local coteja el árbol compuesto autorizado con el efecto Git. [Publicación](../../internal/store/publication_test.go) · [Gate sobre el almacén](../../internal/store/composition_test.go) · [Vinculación del informe](../../internal/validation/composition_test.go) · [Árbol compuesto](../../internal/validation/runner_test.go)

## FODA y entrega a W4.T4

| Factor | Evidencia para la auditoría |
| --- | --- |
| Fortaleza | Confirmación única de aceptación, referencia y salida utilizable. Los informes contradictorios conservan trazabilidad. |
| Debilidad | El almacén local confirma el documento completo y conserva informes exactos bajo su límite de tamaño. El gate de composición comprueba vigencia en el instante de la consulta. |
| Oportunidad | La auditoría puede reproducir la carrera, la reapertura, el resultado negativo conjunto y la resolución transitiva con los mismos fixtures sin acceso operativo. |
| Amenaza | Una aprobación externa obsoleta o una sustitución posterior al gate exige que el flujo de merge coteje de nuevo el commit y sus referencias. El workflow W4.T2 está restringido a sus casos sintéticos. |

W4.T4 recibe el diff desde `6566949`, las pruebas focales e integradas y la evidencia firmada de W4.T2. Debe contrastar de forma independiente autenticación, orden de confirmación y obsolescencia, recuperación, presupuesto y vinculación de composición. La evidencia de un PASS de composición atestado con el contrato nuevo requiere una receta autorizada que emita esa solicitud. W5.T1 exige el resultado de W4.T4 y el entorno autorizado. **NO_GO operativo.**
