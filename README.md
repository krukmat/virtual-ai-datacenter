# virtual-ai-datacenter

Virtual AI Datacenter (VDC) es un framework de desarrollo de software distribuido que coordina unidades de trabajo sobre capacidad ociosa de nodos heterogéneos. Reutiliza la API nativa de AI Horde para distribuir inferencia y el CI del proyecto para validar candidatos. Coordina dependencias, perfiles autorizados, recuperación y publicación verificable. El proyecto conserva la integración y el merge. Los modelos frontier y los orquestadores existentes pueden complementar el flujo. El alcance vigente se especializa en aceptar contribuciones verificables de capacidad voluntaria, sin construir otro orquestador generalista. [Ruta crítica y reutilización](docs/design/SPECIALIZATION-ROADMAP.md).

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

## Diseño

- [Roadmap de implementación y evidencias](docs/design/IMPLEMENTATION-ROADMAP.md)
- [Alcance y gates aprobados](docs/design/W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md)
- [Decisión tecnológica y FODA](docs/design/W2-T1-TECHNOLOGY-DECISION.md)
- [Base del framework y contratos de tipos](docs/design/W2-T1-FRAMEWORK-FOUNDATION.md)
- [Adaptador nativo de AI Horde y evidencias](docs/design/W2-T2-AI-HORDE-NATIVE-API-ADAPTER.md)
- [Certificación sintética de la validación aislada](docs/design/W4-T2-ISOLATED-VALIDATION.md)
- [Publicación transaccional y gate de composición](docs/design/W4-T3-TRANSACTIONAL-PUBLICATION.md)
