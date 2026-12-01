import assert from 'node:assert/strict';

const { repairMermaidForRender } = await import('../src/lib/mermaidRepair.ts');

// 1. Exact failing diagram from user report (media_1796120562509_24db417d.png).
const screenshotDiagram = `graph TD
    subgraph "CodeMentor Application (Windows Desktop AI Assistant)"
        direction LR

        A[Wails Frontend (Svelte/Web)] -- "Wails 런타임 바인딩 (UI 이벤트, API 호출)" --> B(Go Backend: 핵심 로직)

        subgraph "Go Backend 주요 모듈"
            B --> B1(API 및 서비스 레이어)
            B1 --> B2(AI 통합: Gemini, Anthropic, OpenAI 등 동적 연동)
            B1 --> B3(파일 시스템 관리자: Read-Only 작업 강제)
            B1 --> B4(보안: Windows DPAPI 키 보호)
            B1 --> B5(Hand-off 문서 생성/관리자)
        end

        subgraph "주요 프로젝트 구조 및 문서"
            C1[.github/workflows/: CI/CD 워크플로우]
            C2[docs/: 감사 보고서, 설계 문서, Hand-off 기록 등]
            C3[AGENTS.md: AI 에이전트의 동작 원칙 및 규칙]
        end

        subgraph "핵심 원칙 및 기능"
            P1(Zero-Edit 및 Read-Only 원칙)
            P2(완전 격리된 Hand-off 문서 관리)
            P3(Windows DPAPI를 통한 API 키 암호화)
            P4(Zero-Hardcoding 동적 AI 모델 전환)
        end
    end

    B3 -- "강제 적용" --> P1
    B5 -- "구현 및 관리" --> P2
    B4 -- "기반 기술" --> P3
    B2 -- "질문" --> P4`;

const repairedScreenshot = repairMermaidForRender(screenshotDiagram);
assert.ok(repairedScreenshot !== null, 'expected repair output for screenshot diagram');
assert.ok(
  repairedScreenshot.includes('A["Wails Frontend (Svelte/Web)"] -- "Wails 런타임 바인딩 (UI 이벤트, API 호출)" --> B("Go Backend: 핵심 로직")'),
  `unexpected line 5 repair: ${repairedScreenshot}`
);
assert.ok(repairedScreenshot.includes('subgraph "CodeMentor Application (Windows Desktop AI Assistant)"'));
assert.ok(repairedScreenshot.includes('B1(API 및 서비스 레이어)'));
assert.ok(repairedScreenshot.includes('B1 --> B2("AI 통합: Gemini, Anthropic, OpenAI 등 동적 연동")'));
assert.ok(repairedScreenshot.includes('B1 --> B3("파일 시스템 관리자: Read-Only 작업 강제")'));
assert.ok(repairedScreenshot.includes('B1 --> B4("보안: Windows DPAPI 키 보호")'));
assert.ok(repairedScreenshot.includes('B1 --> B5("Hand-off 문서 생성/관리자")'));
assert.ok(repairedScreenshot.includes('C1[".github/workflows/: CI/CD 워크플로우"]'));
assert.ok(repairedScreenshot.includes('C2["docs/: 감사 보고서, 설계 문서, Hand-off 기록 등"]'));
assert.ok(repairedScreenshot.includes('C3["AGENTS.md: AI 에이전트의 동작 원칙 및 규칙"]'));
assert.ok(repairedScreenshot.includes('P1(Zero-Edit 및 Read-Only 원칙)'));
assert.ok(repairedScreenshot.includes('B3 -- "강제 적용" --> P1'));

// 2. Multi-char shape distinction vs false-positive multi-char opener fallback.
const shapeInput = [
  'flowchart LR',
  '    DB[(Users DB: v2)] --> S([Start (v1)])',
  '    S --> C((Core: Go))',
  '    C --> H{{Hex (v1): Check}}',
  '    A[(User) Login] --> R1[/api/v1/auth]',
  '    R1 --> P1[/Input (x)/]',
  '    P1 --> T1[/Top (a)\\]',
  '    T1 --> F>Flag: A/B (1)]',
].join('\n');

const repairedShapes = repairMermaidForRender(shapeInput);
assert.ok(repairedShapes !== null);
assert.ok(repairedShapes.includes('DB[("Users DB: v2")] --> S(["Start (v1)"])'));
assert.ok(repairedShapes.includes('C(("Core: Go"))'));
assert.ok(repairedShapes.includes('H{{"Hex (v1): Check"}}'));
assert.ok(repairedShapes.includes('A["(User) Login"] --> R1["/api/v1/auth"]'));
assert.ok(repairedShapes.includes('P1[/"Input (x)"/]'));
assert.ok(repairedShapes.includes('T1[/"Top (a)"\\]'));
assert.ok(repairedShapes.includes('F>"Flag: A/B (1)"]'));

// 3. Hyphenated node IDs & compact arrows must not swallow arrow hyphens into node IDs.
const compactInput = 'flowchart TD\n    my-node-1[Auth (v1)]-->my-node-2(API: /v2)';
const repairedCompact = repairMermaidForRender(compactInput);
assert.equal(repairedCompact, 'flowchart TD\n    my-node-1["Auth (v1)"]-->my-node-2("API: /v2")');

// 4. Unquoted pipe edge labels and inline dash/dotted/thick edge labels.
const edgeInput = [
  'flowchart LR',
  '    A[Start] -->|HTTP (200): OK| B[Next]',
  '    B -- call (sync): v1 --> C[Done]',
  '    C -. retry (async): 1s .-> D[End]',
  '    D == fast path: (direct) ==> E[Fin]',
].join('\n');
const repairedEdge = repairMermaidForRender(edgeInput);
assert.ok(repairedEdge !== null);
assert.ok(repairedEdge.includes('A[Start] -->|"HTTP (200): OK"| B[Next]'));
assert.ok(repairedEdge.includes('B -- "call (sync): v1" --> C[Done]'));
assert.ok(repairedEdge.includes('C -. "retry (async): 1s" .-> D[End]'));
assert.ok(repairedEdge.includes('D == "fast path: (direct)" ==> E[Fin]'));

// 5. Unquoted subgraph titles.
const sgInput = [
  'flowchart TD',
  '    subgraph Backend (Go: v1)',
  '        direction TB',
  '        subgraph sg1 [Nested (A/B)]',
  '            X[Item (1)]',
  '        end',
  '    end',
].join('\n');
const repairedSg = repairMermaidForRender(sgInput);
assert.ok(repairedSg !== null);
assert.ok(repairedSg.includes('    subgraph "Backend (Go: v1)"'));
assert.ok(repairedSg.includes('        subgraph sg1["Nested (A/B)"]'));
assert.ok(repairedSg.includes('            X["Item (1)"]'));

// 6. Smart curly quotes and <br/> tags.
const quoteBrInput = 'graph LR\n    A[“Hello” (v1)<br/>Line 2] --> B[‘World’: OK]';
const repairedQuoteBr = repairMermaidForRender(quoteBrInput);
assert.ok(repairedQuoteBr !== null);
assert.ok(repairedQuoteBr.includes('A["\'Hello\' (v1)\nLine 2"]'), repairedQuoteBr);
assert.ok(repairedQuoteBr.includes('B["\'World\': OK"]'), repairedQuoteBr);

// 7. Already-valid quoted diagram returns null (no-op).
const alreadyValid = [
  'flowchart TD',
  '    subgraph "Group (1)"',
  '        A["Auth (Go)"] -->|"OK (200)"| B("API: v1")',
  '    end',
].join('\n');
assert.equal(repairMermaidForRender(alreadyValid), null);

// 8. Non-flowchart diagrams (sequenceDiagram, classDiagram, erDiagram) are NOT rewritten by flowchart rules.
const seqDiagram = [
  'sequenceDiagram',
  '    participant A as User (Web)',
  '    A->>B: GET /api/v1 (JSON)',
].join('\n');
assert.equal(repairMermaidForRender(seqDiagram), null);

const seqSmartQuote = 'sequenceDiagram\n    A->>B: “Hi”';
assert.equal(repairMermaidForRender(seqSmartQuote), 'sequenceDiagram\n    A->>B: "Hi"');

const classDiagram = 'classDiagram\n    class AuthService {\n        +Login(user: string)\n    }';
assert.equal(repairMermaidForRender(classDiagram), null);

// 9. XSS payload inside label does not crash repair and remains enclosed for strict + DOMPurify.
const xssLabelInput = 'graph TD\n    A[<script>alert(1)</script> (x)] --> B[<img src=x onerror="alert(1)">]';
const repairedXss = repairMermaidForRender(xssLabelInput);
assert.ok(repairedXss !== null);
assert.ok(repairedXss.includes('A["<script>alert(1)</script> (x)"]'));

// 10. Extended v11 node syntax (@{ ... }) and class shorthand (:::cls) stay intact.
const extInput = 'flowchart LR\n    A["Ok"]:::highlight --> B@{ shape: rect, label: "Ext" }\n    B --> C[Node (v2)]:::warn';
const repairedExt = repairMermaidForRender(extInput);
assert.equal(
  repairedExt,
  'flowchart LR\n    A["Ok"]:::highlight --> B@{ shape: rect, label: "Ext" }\n    B --> C["Node (v2)"]:::warn'
);

console.log('test-mermaid-repair: ok');
