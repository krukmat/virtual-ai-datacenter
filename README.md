# virtual-ai-datacenter

Virtual AI Datacenter (VDC) es un framework de desarrollo de software distribuido que coordina unidades de trabajo sobre capacidad ociosa de nodos heterogéneos. Reutiliza la API nativa de AI Horde para distribuir inferencia y el CI del proyecto para validar candidatos. Coordina dependencias, compatibilidad y autorización de ejecución, recuperación y publicación verificable. La [política CP3](docs/design/SPECIALIZATION-ROADMAP.md#ajuste-anterior-cp3--compatibilidad-sin-acreditación-previa-obligatoria-2026-12-08) elimina la acreditación previa obligatoria en el alcance inicial; CP3-A implementado. El [ajuste CP3-R vigente](docs/design/SPECIALIZATION-ROADMAP.md#ajuste-vigente-cp3--matching-nativo-de-horde-y-garantías-mínimas-2026-12-08) documenta el matching nativo multimodelo implementado y su evidencia de ampliación del pool. El proyecto conserva la integración y el merge. Los modelos frontier y los orquestadores existentes pueden complementar el flujo. El alcance vigente se especializa en aceptar contribuciones verificables de capacidad voluntaria, sin construir otro orquestador generalista. [Ruta crítica y reutilización](docs/design/SPECIALIZATION-ROADMAP.md).

## Arquitectura de alto nivel

```mermaid
flowchart TB
    P["Proyecto consumidor<br/>Plan, tareas y criterios de aceptación"]
    F["Asistencia frontier opcional<br/>Fuera de VDC"]
    V["Virtual AI Datacenter<br/>Dependencias, perfiles y coordinación"]
    H["AI Horde<br/>API nativa, cola y matching"]
    A["Nodo A<br/>CPU / modelo compatible"]
    B["Nodo B<br/>GPU / modelo compatible"]
    C["Nodo C<br/>Otro hardware / modelo compatible"]
    CI["CI del proyecto<br/>Validación aislada"]
    I["Proyecto consumidor<br/>Integración y merge"]
    F -.-> P
    P --> V
    V -->|Tareas admitidas| H
    H <-->|Trabajo y resultado| A
    H <-->|Trabajo y resultado| B
    H <-->|Trabajo y resultado| C
    H -->|Propuestas de parche| V
    V -->|Candidatos exactos| CI
    CI -->|Informe autenticado| V
    V -->|Resultados aceptados| I
```

[Diagramas de distribución, dependencias, validación y estado de ejecución](docs/design/HIGH-LEVEL-ARCHITECTURE.md). Arquitectura objetivo; el flujo integral está pendiente de certificación y la activación operativa sigue en NO_GO.

## Estructura

- `internal/contracts/` contiene los tipos internos del manifiesto, los estados y la propuesta de parche. Las pruebas `*_test.go` están junto a los tipos.
- `internal/horde/` contiene el adaptador productor de AI Horde y sus pruebas locales de contrato.
- `internal/profiles/` comprueba perfiles aprobados, su vigencia y sus revocaciones, y representa observaciones declaradas.
- `internal/artifacts/` comprueba el contenido y las rutas declaradas antes de staging.
- `internal/plans/` calcula el orden de las revisiones y sus dependientes transitivos.
- `internal/store/` implementa el mecanismo local de confirmación y recuperación del archivo de estado.
- `internal/validation/` comprueba el efecto de parches sintéticos y autentica los informes de CI. `cmd/certify-validation/` contiene los casos de certificación.
- `docs/design/` recoge los contratos de arquitectura, el roadmap y las decisiones técnicas.
- `go.mod` declara el módulo Go y la versión mínima. La base utiliza la biblioteca estándar.

## Desarrollo local

Instala Go 1.26 o posterior desde la [distribución oficial](https://go.dev/doc/install). La base se verificó con Go 1.26.5. Ejecuta los comandos desde la raíz del repositorio. Basta con Go instalado para compilar y probar la biblioteca.

```sh
go version
go build ./...
go test -count=1 -v ./...
go vet ./...
gofmt -l cmd internal
```

`go build` comprueba la compilación de la biblioteca. `go test` descubre las pruebas de contrato y `gofmt -l` devuelve una lista vacía con los archivos formateados. Las pruebas son locales y no requieren credenciales ni servicios. Los comandos se pueden ejecutar sin resolución de módulos externos con `GOTOOLCHAIN=local` y `GOPROXY=off`.

## Lotes de mantenimiento verificables

Desde la raíz, con Go 1.26.5, Git y `gh` autenticado, compila el CLI y reproduce el recorrido local con transporte simulado.

```sh
GOTOOLCHAIN=local GOPROXY=off go build -o /tmp/vdc-batch ./cmd/vdc-batch
GOTOOLCHAIN=local GOPROXY=off go test -count=1 -v ./cmd/vdc-batch -run '^TestMaintenanceBatch$'
```

El JSON del lote contiene `Tasks`, cada una con `Manifest`, `Event`, `Messages` y `Artifacts`. El JSON de política lo prepara el operador de confianza. Contiene `Origin`, `Account`, `Actor`, `Profiles` aprobados y `Tasks` con las autorizaciones exactas, parámetros de solicitud y ventanas. Se usan los nombres de los campos Go, bytes en base64 y duraciones en nanosegundos. La prueba `TestMaintenanceBatch` produce ambos ejemplos. El proceso de despacho recibe la credencial por `VDC_HORDE_API_KEY`.

Para mantenimiento público de bajo impacto, el perfil puede incluir `Compatibility` con `Account` y `Observations` en lugar de `Variant` y `Evidence`. Cada observación identifica una instancia, un worker y un modelo, con fuente, fecha y límites. Las nuevas solicitudes requieren `Available`, `SupportsChat`, `SupportsJSONSchema` (o `SupportsStrictSchema`) y `RefusesPromptOverflow`.

La autorización referencia esa revisión de perfil, marca `PublicInput: true`, deja `Request.Model` vacío y aporta `ModelKudos` con una cota entera positiva por alternativa cotizada para esos mensajes y límites. `InputTokens` debe cubrir el snapshot para todas las alternativas. VDC envía hasta cinco modelos y los workers compatibles autorizados. Reserva la cota más alta entre los modelos enviados, sujeta a `Request.MaxKudos` y al presupuesto de la tarea. AI Horde elige el par. VDC registra las alternativas, pares, modo y bytes exactos antes del envío para que `resume` reutilice el intento. Los perfiles acreditados y las reservas históricas de un modelo conservan el formato estricto original.

```sh
/tmp/vdc-batch run --store "$store" --batch "$batch" --policy "$policy"
/tmp/vdc-batch resume --store "$store" --batch "$batch" --policy "$policy"
/tmp/vdc-batch status --store "$store" --batch "$batch"
/tmp/vdc-batch export --store "$store" --batch "$batch"
```

Usa un directorio dedicado en un sistema de archivos local. Cada invocación de despacho avanza hasta un intercambio por revisión. `resume` reutiliza los intentos persistidos. Si se interrumpió el registro inicial, repite `run` con las mismas entradas. La salida JSON informa estado y motivo por tarea. `export` incluye los bytes exactos del parche y del informe autenticado y los digests de su publicación vigente.

El paso del operador de CI usa el intento original que aparece en `status`. Debe aportar por un canal de confianza el commit de `main` y el número de la ejecución manual hospedada, antes de ejecutar la receta. Los comandos comparten `--store`, `--project`, `--task`, `--revision` y `--attempt`.

- `reserve-validation` recibe `--request`, `--ci-commit` y `--ci-run`. Mantiene una reserva por candidato y fija el primer intento de CI.
- `export-validation --public` prepara la solicitud reservada y el parche exacto para enviarlos al workflow. El archivo incluye únicamente lo necesario para evaluar ese candidato.
- `validate` recibe `--repository` con el checkout en la base fijada y `--report` con una ruta nueva. Se ejecuta en el run hospedado reservado, con Git y la imagen Docker precargada.
- `publish` recibe `--report` y `--contract`. Verifica la atestación de GitHub y publica el resultado contra el estado vigente del almacén.

La receta inicial se limita al repositorio público VDC y a modificaciones de fuentes existentes en `internal/contracts` e `internal/plans`. Ejecuta los tests protegidos en el contenedor fijado, sin red ni credenciales. Cualquier transferencia a CI requiere autorización para publicar los datos. Antes de integrar un parche, el consumidor coteja su base con `git rev-parse HEAD`. Si el SHA cambia, prepara una nueva revisión y valida de nuevo con su CI antes del merge.

Para un candidato expresamente público, despacha el modo `public_candidate` y toma `run_id` del enlace que devuelve GitHub. Este modo usa el mismo commit para la base y el workflow. El run espera hasta tres minutos por la etiqueta anotada `vdc-validation-$run_id`, cuyo mensaje contiene el JSON exportado. Publicar la etiqueta hace público ese archivo. Configura `project`, `task`, `revision` y `attempt` según el candidato en `status`.

```bash
gh workflow run isolated-validation.yml --ref main -f public_candidate=true
ci_commit=$(gh run view "$run_id" --json headSha --jq .headSha)
candidate=(--store "$store" --project "$project" --task "$task" --revision "$revision" --attempt "$attempt")
/tmp/vdc-batch reserve-validation "${candidate[@]}" --request "$request_id" --ci-commit "$ci_commit" --ci-run "$run_id"
/tmp/vdc-batch export-validation "${candidate[@]}" --public > "$workdir/public-candidate.json"
git tag --no-sign --annotate --cleanup=verbatim --file "$workdir/public-candidate.json" "vdc-validation-$run_id" "$ci_commit"
git push origin "refs/tags/vdc-validation-$run_id"
gh run watch "$run_id" --exit-status
gh run download "$run_id" -n maintenance-validation-1 -D "$workdir/validation"
/tmp/vdc-batch publish "${candidate[@]}" --report "$workdir/validation/reports/candidate.json" --contract "$contract"
```

Los mantenedores pueden reproducir el recorrido hospedado con datos públicos de prueba. La ejecución sube los manifiestos y los informes atestados como artefactos, y exporta las dos publicaciones en un artefacto separado.

```sh
gh workflow run isolated-validation.yml --ref main -f maintenance=true
gh run list --workflow isolated-validation.yml --limit 5
gh run watch RUN_ID --exit-status
gh run download RUN_ID -n maintenance-publications-1
```

El despacho de prueba usa un transporte controlado en memoria. La activación operativa CP3 sigue bloqueada. CP3-A y CP3-R.2 están implementados. El saldo positivo de kudos no es un requisito absoluto: comprobar la admisibilidad de la tarea exacta sin retención previa inaccesible, conservar las cotizaciones positivas y los topes de presupuesto. Verificar compatibilidad, autorización, capacidad y presupuesto antes de operar. La lista de workers puede exigir retención según la instancia. Consultar el [gate CP3-B con saldo cero](docs/design/SPECIALIZATION-ROADMAP.md#cp3-b--admisión-con-saldo-cero-de-kudos-2026-12-08). No simular acreditaciones ni cotizaciones.

## Diseño

- [Roadmap de implementación y evidencias](docs/design/IMPLEMENTATION-ROADMAP.md)
- [Alcance y gates aprobados](docs/design/W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md)
- [Decisión tecnológica y FODA](docs/design/W2-T1-TECHNOLOGY-DECISION.md)
- [Base del framework y contratos de tipos](docs/design/W2-T1-FRAMEWORK-FOUNDATION.md)
- [Adaptador nativo de AI Horde y evidencias](docs/design/W2-T2-AI-HORDE-NATIVE-API-ADAPTER.md)
- [Certificación sintética de la validación aislada](docs/design/W4-T2-ISOLATED-VALIDATION.md)
- [Publicación transaccional y gate de composición](docs/design/W4-T3-TRANSACTIONAL-PUBLICATION.md)
