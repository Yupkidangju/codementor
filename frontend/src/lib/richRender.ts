import DOMPurify from 'dompurify';
import { extractTableTSV } from './clipboard.ts';
import { repairMermaidForRender } from './mermaidRepair.ts';

export interface VisualZoomPayload {
  kind: 'mermaid' | 'chart' | 'image';
  code: string;
  imageDataUri?: string;
  imageMimeType?: string;
  captureId?: string;
  imageExpired?: boolean;
  title?: string;
}

export interface BlockExportPayload {
  kind: 'code' | 'visual';
  element: HTMLElement;
  suggestedTitle: string;
  clientX: number;
  clientY: number;
}

export interface RichMarkdownActionOptions {
  contentKey: string;
  isStreaming?: boolean;
  onZoom?: (payload: VisualZoomPayload) => void;
  onExportBlock?: (payload: BlockExportPayload) => void;
}

interface ChartLikeInstance {
  destroy: () => void;
}

let mermaidLoader: Promise<(typeof import('mermaid'))['default']> | null = null;
let mermaidUidCounter = 0;

async function getMermaid() {
  if (!mermaidLoader) {
    mermaidLoader = import('mermaid').then((mod) => {
      const m = mod.default;
      m.initialize({
        startOnLoad: false,
        securityLevel: 'strict',
        theme: 'neutral',
        htmlLabels: false,
        suppressErrorRendering: true,
        flowchart: { htmlLabels: false },
        fontFamily: "'Inter', 'Pretendard', system-ui, sans-serif",
      });
      return m;
    });
  }
  return mermaidLoader;
}

function removeMermaidScratchNodes(renderId: string, inside: HTMLElement): void {
  if (typeof document === 'undefined') return;
  for (const id of [renderId, `d${renderId}`]) {
    const stray = document.getElementById(id);
    if (stray && !inside.contains(stray)) {
      stray.remove();
    }
  }
}

function readVisualSource(block: HTMLElement): string {
  return block.querySelector<HTMLElement>('.md-visual-source code, .md-visual-raw code')?.textContent ?? '';
}

function readCopySource(btn: HTMLElement): string {
  const visualBlock = btn.closest<HTMLElement>('.md-visual-block');
  if (visualBlock) {
    return readVisualSource(visualBlock);
  }
  const codeBlock = btn.closest<HTMLElement>('.md-code-block');
  if (codeBlock) {
    return codeBlock.querySelector<HTMLElement>('pre code')?.textContent ?? '';
  }
  return btn.getAttribute('data-copy-code') ?? '';
}

const activeCharts = new WeakMap<HTMLElement, ChartLikeInstance>();
const pendingVisualRenders = new WeakMap<HTMLElement, Promise<void>>();

export function destroyVisualContainer(container: HTMLElement): void {
  const existing = activeCharts.get(container);
  if (existing) {
    try {
      existing.destroy();
    } catch {
      // Ignore chart cleanup errors during unmount.
    }
    activeCharts.delete(container);
  }
}

function escapePlain(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

function renderVisualError(container: HTMLElement, title: string, reason: string, rawCode: string) {
  destroyVisualContainer(container);
  container.innerHTML =
    `<div class="md-visual-error">` +
    `<div class="md-visual-error-title mono">${escapePlain(title)}: ${escapePlain(reason)}</div>` +
    `<pre class="md-visual-raw"><code>${escapePlain(rawCode)}</code></pre>` +
    `</div>`;
}

const ALLOWED_CHART_TYPES = new Set([
  'bar',
  'line',
  'pie',
  'doughnut',
  'radar',
  'polarArea',
  'scatter',
  'bubble',
]);

function sanitizeMermaidSvg(svg: string): string {
  return typeof window !== 'undefined' && typeof DOMPurify?.sanitize === 'function'
    ? DOMPurify.sanitize(svg, {
        USE_PROFILES: { svg: true, svgFilters: true },
        FORBID_TAGS: [
          'script',
          'iframe',
          'object',
          'embed',
          'foreignObject',
          'animate',
          'animateMotion',
          'animateTransform',
          'set',
          'use',
          'image',
          'feImage',
        ],
        FORBID_ATTR: ['onerror', 'onload', 'onclick', 'onmouseover', 'onfocus', 'xlink:href'],
      })
    : svg;
}

export async function renderVisualIntoContainer(
  container: HTMLElement,
  kind: 'mermaid' | 'chart',
  code: string,
  opts?: { heightPx?: number; cancelled?: () => boolean }
): Promise<void> {
  const cancelled = opts?.cancelled ?? (() => false);
  const heightPx = opts?.heightPx ?? 240;

  const task = (async () => {
    destroyVisualContainer(container);

    if (kind === 'mermaid') {
      mermaidUidCounter += 1;
      const renderId = `cm-mermaid-${mermaidUidCounter}-${Date.now().toString(36)}`;
      const retryRenderId = `${renderId}-repair`;
      try {
        const mermaid = await getMermaid();
        if (cancelled()) return;
        try {
          const { svg } = await mermaid.render(renderId, code);
          if (cancelled()) return;
          container.innerHTML = sanitizeMermaidSvg(svg);
          return;
        } catch (primaryErr) {
          if (cancelled()) return;
          const primaryMsg = primaryErr instanceof Error ? primaryErr.message : String(primaryErr);
          const repaired = repairMermaidForRender(code);
          if (repaired !== null) {
            try {
              const { svg } = await mermaid.render(retryRenderId, repaired);
              if (cancelled()) return;
              container.innerHTML = sanitizeMermaidSvg(svg);
              return;
            } catch {
              // Fall through to show the original diagram syntax error and raw source.
            }
          }
          if (cancelled()) return;
          renderVisualError(container, 'Mermaid 구문 오류', primaryMsg, code);
        }
      } catch (err) {
        if (cancelled()) return;
        const msg = err instanceof Error ? err.message : String(err);
        renderVisualError(container, 'Mermaid 구문 오류', msg, code);
      } finally {
        removeMermaidScratchNodes(renderId, container);
        removeMermaidScratchNodes(retryRenderId, container);
      }
      return;
    }

    let parsed: unknown;
    try {
      parsed = JSON.parse(code);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      renderVisualError(container, 'Chart JSON 파싱 오류', msg, code);
      return;
    }

    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      renderVisualError(container, 'Chart 스펙 오류', '최상위 값은 JSON 객체여야 합니다.', code);
      return;
    }

    const spec = parsed as {
      type?: unknown;
      data?: unknown;
      options?: Record<string, unknown>;
    };
    if (typeof spec.type !== 'string' || !ALLOWED_CHART_TYPES.has(spec.type)) {
      renderVisualError(
        container,
        'Chart 스펙 오류',
        `지원하지 않는 차트 type입니다: ${String(spec.type ?? '(없음)')}`,
        code
      );
      return;
    }
    if (!spec.data || typeof spec.data !== 'object' || Array.isArray(spec.data)) {
      renderVisualError(container, 'Chart 스펙 오류', '"data" 객체가 필요합니다.', code);
      return;
    }

    try {
      const { default: Chart } = await import('chart.js/auto');
      if (cancelled()) return;

      container.innerHTML = '';
      const canvasWrap = document.createElement('div');
      canvasWrap.className = 'md-chart-canvas-wrap';
      canvasWrap.style.height = `${heightPx}px`;
      const canvas = document.createElement('canvas');
      canvasWrap.appendChild(canvas);
      container.appendChild(canvasWrap);

      const rawOptions =
        spec.options && typeof spec.options === 'object' && !Array.isArray(spec.options)
          ? spec.options
          : {};
      const dpr =
        typeof window !== 'undefined' &&
        typeof window.devicePixelRatio === 'number' &&
        Number.isFinite(window.devicePixelRatio)
          ? Math.max(1, Math.min(window.devicePixelRatio, 2))
          : 1;
      const chartOptions = {
        ...rawOptions,
        responsive: true,
        maintainAspectRatio: false,
        animation: false as const,
        devicePixelRatio: dpr,
      };

      const instance = new Chart(canvas, {
        type: spec.type as never,
        data: spec.data as never,
        options: chartOptions as never,
      });
      activeCharts.set(container, instance);
    } catch (err) {
      if (cancelled()) return;
      const msg = err instanceof Error ? err.message : String(err);
      renderVisualError(container, 'Chart 렌더링 오류', msg, code);
    }
  })();

  pendingVisualRenders.set(container, task);
  try {
    await task;
  } finally {
    if (pendingVisualRenders.get(container) === task) {
      pendingVisualRenders.delete(container);
    }
  }
}

export async function renderVisualsInContainer(
  root: HTMLElement,
  opts?: { heightPx?: number; cancelled?: () => boolean }
): Promise<void> {
  const blocks: HTMLElement[] = [];
  if (root.matches?.('.md-visual-block[data-visual-kind]')) {
    blocks.push(root);
  }
  root.querySelectorAll<HTMLElement>('.md-visual-block[data-visual-kind]').forEach((el) => {
    if (!blocks.includes(el)) {
      blocks.push(el);
    }
  });

  const tasks: Promise<void>[] = [];
  for (const block of blocks) {
    if (block.classList.contains('is-streaming') || block.getAttribute('data-visual-streaming') === 'true') {
      continue;
    }
    const kindAttr = block.getAttribute('data-visual-kind');
    if (kindAttr !== 'mermaid' && kindAttr !== 'chart') continue;
    const stage = block.querySelector<HTMLElement>('.md-visual-stage');
    if (!stage) continue;

    const inflight = pendingVisualRenders.get(stage);
    if (inflight) {
      tasks.push(inflight);
      continue;
    }
    if (stage.querySelector('svg, canvas, .md-visual-error')) {
      continue;
    }
    const code = readVisualSource(block);
    tasks.push(
      renderVisualIntoContainer(stage, kindAttr, code, {
        heightPx: opts?.heightPx ?? 240,
        cancelled: opts?.cancelled,
      })
    );
  }
  if (tasks.length > 0) {
    await Promise.all(tasks);
  }
}

export function destroyVisualsInContainer(root: HTMLElement): void {
  if (root.matches?.('.md-visual-stage')) {
    destroyVisualContainer(root);
  }
  root.querySelectorAll<HTMLElement>('.md-visual-stage').forEach((stage) => destroyVisualContainer(stage));
}

export function enhanceRichMarkdown(node: HTMLElement, initialOpts: RichMarkdownActionOptions) {
  let opts = initialOpts;
  let generation = 0;
  let destroyed = false;

  const cleanupContainers = () => {
    const stages = node.querySelectorAll<HTMLElement>('.md-visual-stage');
    stages.forEach((stage) => destroyVisualContainer(stage));
  };

  const renderAllVisuals = () => {
    if (destroyed) return;
    generation += 1;
    const myGen = generation;
    cleanupContainers();
    if (opts.isStreaming) return;

    const blocks = node.querySelectorAll<HTMLElement>('.md-visual-block[data-visual-kind]');
    blocks.forEach((block) => {
      if (block.classList.contains('is-streaming')) return;
      const kindAttr = block.getAttribute('data-visual-kind');
      if (kindAttr !== 'mermaid' && kindAttr !== 'chart') return;
      const code = readVisualSource(block);
      const stage = block.querySelector<HTMLElement>('.md-visual-stage');
      if (!stage) return;
      void renderVisualIntoContainer(stage, kindAttr, code, {
        heightPx: 240,
        cancelled: () => destroyed || myGen !== generation || !node.isConnected,
      });
    });
  };

  const handleClick = (ev: MouseEvent) => {
    const target = ev.target as HTMLElement | null;
    if (!target) return;

    const copyBtn = target.closest<HTMLButtonElement>('button[data-copy-action="code"], button[data-copy-code]');
    if (copyBtn) {
      const codeText = readCopySource(copyBtn);
      navigator.clipboard?.writeText(codeText).catch(() => {});
      copyBtn.textContent = '복사됨';
      setTimeout(() => {
        if (copyBtn.isConnected) copyBtn.textContent = '복사';
      }, 800);
      return;
    }

    const tsvBtn = target.closest<HTMLButtonElement>('button[data-copy-action="table-tsv"]');
    if (tsvBtn) {
      const table = tsvBtn.closest('.md-table-wrap')?.querySelector<HTMLTableElement>('table');
      if (table) {
        const tsv = extractTableTSV(table);
        navigator.clipboard?.writeText(tsv).catch(() => {});
        tsvBtn.textContent = '복사됨';
        setTimeout(() => {
          if (tsvBtn.isConnected) tsvBtn.textContent = 'TSV';
        }, 800);
      }
      return;
    }

    const exportBtn = target.closest<HTMLButtonElement>('button[data-export-block]');
    if (exportBtn && opts.onExportBlock) {
      const kind = exportBtn.getAttribute('data-export-block') === 'visual' ? 'visual' : 'code';
      const blk = exportBtn.closest<HTMLElement>(kind === 'visual' ? '.md-visual-block' : '.md-code-block');
      if (blk) {
        const rect = exportBtn.getBoundingClientRect();
        const label =
          kind === 'visual'
            ? blk.getAttribute('data-visual-kind') || 'diagram'
            : blk.querySelector('.md-code-head span')?.textContent?.trim() || 'code';
        opts.onExportBlock({
          kind,
          element: blk,
          suggestedTitle: `codementor_${label}`,
          clientX: Math.round(rect.right),
          clientY: Math.round(rect.bottom + 4),
        });
      }
      return;
    }

    const actionBtn = target.closest<HTMLButtonElement>('button[data-visual-action]');
    if (!actionBtn) return;
    const block = actionBtn.closest<HTMLElement>('.md-visual-block');
    if (!block) return;

    const action = actionBtn.getAttribute('data-visual-action');
    if (action === 'toggle') {
      const stage = block.querySelector<HTMLElement>('.md-visual-stage');
      const source = block.querySelector<HTMLElement>('.md-visual-source');
      if (!stage || !source) return;
      const showingSource = !source.hasAttribute('hidden');
      if (showingSource) {
        source.setAttribute('hidden', '');
        stage.removeAttribute('hidden');
        actionBtn.textContent = '코드';
      } else {
        source.removeAttribute('hidden');
        stage.setAttribute('hidden', '');
        actionBtn.textContent = '렌더';
      }
      return;
    }

    if (action === 'zoom') {
      const kindAttr = block.getAttribute('data-visual-kind');
      const code = readVisualSource(block);
      if ((kindAttr === 'mermaid' || kindAttr === 'chart') && opts.onZoom) {
        opts.onZoom({ kind: kindAttr, code });
      }
    }
  };

  node.addEventListener('click', handleClick);
  queueMicrotask(renderAllVisuals);

  return {
    update(nextOpts: RichMarkdownActionOptions) {
      const changed =
        nextOpts.contentKey !== opts.contentKey ||
        Boolean(nextOpts.isStreaming) !== Boolean(opts.isStreaming);
      opts = nextOpts;
      if (changed) {
        queueMicrotask(renderAllVisuals);
      }
    },
    destroy() {
      destroyed = true;
      generation += 1;
      node.removeEventListener('click', handleClick);
      cleanupContainers();
    },
  };
}
