# Virtual AI Datacenter — Arquitectura de alto nivel

Vista de la arquitectura base. La [política CP3 vigente](SPECIALIZATION-ROADMAP.md#ajuste-vigente-cp3--compatibilidad-sin-acreditación-previa-obligatoria-2026-12-08) sustituye la obligatoriedad de perfiles acreditados por compatibilidad técnica y autorización para el alcance inicial; las referencias de acreditación de estos diagramas describen la arquitectura histórica. Ajuste de código pendiente. La [ruta crítica de especialización vigente](SPECIALIZATION-ROADMAP.md) acota la primera entrega a lotes de parches independientes y una interfaz consumible; conserva el grafo y difiere el gate de composición multiparche de VDC. Los diagramas de composición y dependencias representan capacidades de la arquitectura, no el alcance certificado de la primera entrega. Base documental: `88adcb8319423f37157cb0e286bb5c7e71930b1f`. [Contratos de W1](W1-T5-ARCHITECTURE-CLOSURE-AND-IMPLEMENTATION-PLAN.md) · [Roadmap vigente](IMPLEMENTATION-ROADMAP.md).

VDC es un framework para aprovechar capacidad ociosa de nodos heterogéneos en desarrollo de software distribuido. No compite con los modelos frontier ni pretende reemplazar el entorno de desarrollo del proyecto. Reutiliza AI Horde y el CI existente. Los diagramas describen la arquitectura objetivo, no una operación real ya certificada.

## 1. Contexto de la solución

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

El proyecto consumidor conserva plan, contratos, política y merge. VDC coordina las unidades de trabajo y sus resultados. AI Horde gestiona la cola y la asignación a workers compatibles; el worker/supervisor aplica la política de ociosidad. Un nodo ejecuta una inferencia con su modelo local completo: no se reparte un modelo entre máquinas. Los modelos y equipos mostrados son ejemplos de heterogeneidad, no un inventario ni una acreditación real. El asistente frontier es opcional, externo al coordinador; no implica un proveedor alternativo automático.

## 2. Paralelismo y dependencias

```mermaid
flowchart TB
    P["Proyecto: plan y contratos de módulos"]
    V["VDC: dependencias y perfiles acreditados"]
    H["AI Horde: asignación a workers elegibles"]
    A["Tarea A: importación CSV<br/>Worker elegible A"]
    B["Tarea B: endpoint API<br/>Worker elegible B"]
    VA["Validación y aceptación A"]
    VB["Validación y aceptación B"]
    G{"Ambas salidas<br/>aceptadas y vigentes"}
    D["Tarea C: interfaz de usuario<br/>Dependiente de A y B"]
    VC["Validación y aceptación C"]
    M["Proyecto: composición exacta<br/>Gate de integración y merge"]
    P --> V --> H
    H --> A --> VA --> G
    H --> B --> VB --> G
    G -->|Sí: nueva admisión| D --> VC --> M
    G -->|No| W["Esperar o replanificar"]
    VA --> M
    VB --> M
```

Ejemplo conceptual del caso de módulos de inventario de W0.T1. El proyecto fija contratos compatibles para A y B y VDC habilita su despacho concurrente cuando existen perfiles y capacidad autorizados. C solo se admite después de aceptar ambas salidas vigentes, y también se distribuye vía el adaptador de AI Horde (flecha resumida para facilitar lectura). Las tres publicaciones se componen y se comprueban en el gate del proyecto. La asignación concreta de workers no la decide VDC; la realiza Horde dentro de la lista permitida. Un cambio de dependencia invalida las revisiones afectadas.

## 3. Separación de responsabilidades y confianza

```mermaid
flowchart TB
    S["VDC: manifiesto, base y snapshot fijados"]
    L["VDC: admisión, presupuesto y concesión"]
    H["AI Horde: inferencia autorizada"]
    P["VDC: parche inmutable y SHA-256"]
    R["VDC: autorización y reserva de CI"]
    C["CI aislado: aplica el parche<br/>Comprueba ámbito y ejecuta receta"]
    E["Informe autenticado<br/>Identidad, ejecución y digest"]
    G{"Vigencia, autenticidad<br/>y checks obligatorios"}
    A["VDC: publicación única"]
    M["Proyecto: composición y merge"]
    X["No publicar<br/>Bloquear o replanificar"]
    S --> L --> H --> P --> R --> C --> E --> G
    G -->|PASS vigente| A --> M
    G -->|FAIL, incertidumbre u obsolescencia| X
    L -.->|Sin autorización| X
    class R pending
    classDef pending stroke:#b7791f,stroke-width:2px,stroke-dasharray:5 3
```

La ruta no confunde inferencia con ejecución de software: los workers devuelven texto, el CI ejecuta las pruebas en un entorno restringido y el proyecto conserva autoridad de integración. La reserva de CI resaltada sigue pendiente de cierre A02; A01 corrige compatibilidad de admisión con la receta y A03 certifica la composición multiparche. Los checks y la autenticación no acreditan corrección universal ni sustituyen la política del proyecto.

## 4. Estado y ruta restante

```mermaid
flowchart LR
    W["W0–W3<br/>Cerradas"] --> C["W4.T1–T3<br/>Cerradas"]
    C --> A["W4.T4<br/>A01–A03 y revisión focal"]
    A --> F["W5.T1<br/>Flujo distribuido integrado"]
    F --> O["W5.T2<br/>Gate de activación"]
    O --> U["W5.T3<br/>Valor operativo"]
    class W,C done
    class A,F pending
    class O,U blocked
    classDef done stroke:#22863a,stroke-width:2px
    classDef pending stroke:#b7791f,stroke-width:2px
    classDef blocked stroke:#6e7781,stroke-dasharray:5 3
```

- **Implementado y comprobado por componentes:** adaptador nativo, perfiles, grafo, almacén transaccional, admisión, despacho, staging y publicación. W4.T2 certificó ocho grupos de casos sintéticos con CI real y atestación; W4.T3 reportó su gate local, no el cierre integral.
- **Pendiente:** cierre focal W4.T4 y certificación W5.T1 de concurrencia, dependencias, recuperación, validación y composición en un flujo integrado controlado.
- **NO_GO operativo:** W5.T2 exige evidencia de perfiles reales, workers/instancia autorizados, ociosidad y perímetro, CI, presupuesto y autorización expresa. W5.T3 mide el valor de trabajo ordinario autorizado, no superioridad obligatoria frente a un frontier model.

Progreso histórico a esta base: 17/21 tareas (81,0 %). Los diagramas no añaden tareas ni cierran gates. No introducen nuevos componentes, servicios ni dependencias.
