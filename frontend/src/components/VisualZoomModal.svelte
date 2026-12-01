<script lang="ts">
  import { untrack } from 'svelte';
  import {
    destroyVisualContainer,
    renderVisualIntoContainer,
    type VisualZoomPayload,
  } from '../lib/richRender.js';

  interface Props {
    visual: VisualZoomPayload | null;
    onSaveImage?: (dataUri: string, mimeType: string, suggestedName: string, captureId?: string) => void;
    onClose: () => void;
  }

  let { visual, onSaveImage, onClose }: Props = $props();

  let showSource = $state(false);
  let copied = $state(false);
  let stageEl = $state<HTMLElement | null>(null);

  $effect(() => {
    const current = visual;
    if (!current) return;
    untrack(() => {
      showSource = false;
      copied = false;
    });
  });

  $effect(() => {
    const el = stageEl;
    const current = visual;
    const isSource = showSource;
    if (!el || !current || isSource || current.kind === 'image') return;

    let aborted = false;
    void renderVisualIntoContainer(el, current.kind, current.code, {
      heightPx: 440,
      cancelled: () => aborted,
    });

    return () => {
      aborted = true;
      destroyVisualContainer(el);
    };
  });

  function copySource() {
    if (!visual?.code) return;
    navigator.clipboard?.writeText(visual.code).catch(() => {});
    copied = true;
    setTimeout(() => {
      copied = false;
    }, 800);
  }

  function handleKeydown(ev: KeyboardEvent) {
    if (visual && ev.key === 'Escape') {
      ev.stopPropagation();
      onClose();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if visual}
  <button
    type="button"
    class="zoom-backdrop"
    aria-label="확대 창 닫기"
    onclick={onClose}
  ></button>
  <div
    class="zoom-modal"
    role="dialog"
    aria-modal="true"
    aria-label="다이어그램 및 차트 확대 보기"
    tabindex="-1"
  >
    <header class="zoom-head">
      <div class="zoom-title-wrap">
        <span class="zoom-badge mono">
          {visual.kind === 'image' ? 'SCREENSHOT' : visual.kind === 'mermaid' ? 'MERMAID' : 'CHART.JS'}
        </span>
        <span class="zoom-title">{visual.title || '확대 보기'}</span>
      </div>
      <div class="zoom-actions">
        {#if visual.kind === 'image'}
          {#if onSaveImage && visual.imageDataUri && !visual.imageExpired}
            <button
              type="button"
              class="z-btn"
              onclick={() =>
                onSaveImage?.(
                  visual?.imageDataUri || '',
                  visual?.imageMimeType || 'image/png',
                  visual?.title || 'browser_screenshot',
                  visual?.captureId
                )
              }
            >
              이미지 저장
            </button>
          {/if}
        {:else}
          <button type="button" class="z-btn" onclick={() => (showSource = !showSource)}>
            {showSource ? '렌더 보기' : '코드 보기'}
          </button>
          <button type="button" class="z-btn" onclick={copySource}>
            {copied ? '복사됨' : '복사'}
          </button>
        {/if}
        <button type="button" class="z-btn primary" onclick={onClose}>닫기</button>
      </div>
    </header>

    <div class="zoom-body">
      {#if visual.kind === 'image'}
        <div class="zoom-stage">
          {#if visual.imageDataUri && !visual.imageExpired}
            <img
              class="zoom-image"
              src={visual.imageDataUri}
              alt={visual.title || '브라우저 스크린샷'}
            />
          {:else}
            <div class="zoom-expired mono" role="status">
              연결 해제 또는 세션 만료로 이미지를 표시할 수 없습니다 (메타데이터만 보관)
            </div>
          {/if}
        </div>
      {:else if showSource}
        <pre class="zoom-source"><code>{visual.code}</code></pre>
      {:else}
        <div class="zoom-stage" bind:this={stageEl}></div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .zoom-backdrop {
    position: fixed;
    inset: 0;
    z-index: 80;
    border: 0;
    padding: 0;
    border-radius: 0;
    background: var(--bg-scrim);
  }

  .zoom-modal {
    position: fixed;
    inset: 20px;
    z-index: 85;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    box-shadow: var(--shadow-elevated);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .zoom-head {
    flex-shrink: 0;
    padding: 8px 12px;
    border-bottom: 1px solid var(--border-hairline);
    background: var(--bg-subtle);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .zoom-title-wrap {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .zoom-badge {
    padding: 1px 6px;
    font-size: 10px;
    font-weight: 700;
    background: var(--accent-tint);
    color: var(--accent-primary);
    border: 1px solid var(--border-hairline);
  }

  .zoom-title {
    font-size: 12.5px;
    font-weight: 700;
    color: var(--ink-primary);
  }

  .zoom-actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .z-btn {
    height: 24px;
    padding: 0 9px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    color: var(--ink-secondary);
  }

  .z-btn:hover {
    border-color: var(--border-strong);
    color: var(--ink-primary);
  }

  .z-btn.primary {
    background: var(--accent-primary);
    border-color: var(--accent-primary);
    color: var(--ink-on-accent);
    font-weight: 600;
  }

  .zoom-body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 16px;
    background: var(--bg-canvas);
  }

  .zoom-stage {
    min-height: 100%;
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: auto;
  }

  .zoom-stage :global(svg) {
    max-width: 100%;
    height: auto;
  }

  .zoom-image {
    max-width: 100%;
    max-height: 100%;
    object-fit: contain;
    border: 1px solid var(--border-hairline);
    background: var(--bg-surface);
  }

  .zoom-expired {
    padding: 14px 16px;
    border: 1px dashed var(--border-strong);
    background: var(--bg-surface);
    color: var(--ink-muted);
    font-size: 11.5px;
    text-align: center;
  }

  .zoom-title-wrap {
    min-width: 0;
  }

  .zoom-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .zoom-source {
    margin: 0;
    padding: 12px;
    background: var(--bg-surface);
    border: 1px solid var(--border-hairline);
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.5;
    overflow: auto;
    white-space: pre-wrap;
    word-break: break-word;
  }
</style>
