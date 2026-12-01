import { Events } from '@wailsio/runtime';
import {
  BrowserService,
  ChatService,
  ConfigSecretService,
  ExportService,
  GitService,
  HandoffService,
  SearchService,
  SkillService,
  WindowService,
  WorkspaceService,
} from '../../bindings/codementor/internal/app/index.js';
import type {
  BrowserReadEvent,
  BrowserStatusEvent,
  ChatDeltaEvent,
  ChatDoneEvent,
  ChatErrorEvent,
  ChatStateEvent,
  ChatThoughtDeltaEvent,
  GitProgressEvent,
  HandoffActionEvent,
  HandoffUpdatedEvent,
  MediaStatusEvent,
  SearchReadEvent,
  SkillDraftEvent,
  SkillReadEvent,
  SkillsUpdatedEvent,
  ToolReadEvent,
  WorkspaceUpdatedEvent,
} from '../../bindings/codementor/internal/app/index.js';
import {
  CodementorBrowserStatus,
  CodementorChatBrowserRead,
  CodementorChatDelta,
  CodementorChatDone,
  CodementorChatError,
  CodementorChatHandoffAction,
  CodementorChatSearchRead,
  CodementorChatSkillDraft,
  CodementorChatSkillRead,
  CodementorChatState,
  CodementorChatThoughtDelta,
  CodementorChatToolRead,
  CodementorGitProgress,
  CodementorHandoffUpdated,
  CodementorMediaStatus,
  CodementorSkillsUpdated,
  CodementorWorkspaceUpdated,
} from '../../bindings/events/index.js';

export type DrawerID = 'none' | 'files' | 'handoff' | 'sessions' | 'settings';

export const bridge = {
  browser: BrowserService,
  chat: ChatService,
  config: ConfigSecretService,
  export: ExportService,
  git: GitService,
  handoff: HandoffService,
  search: SearchService,
  skills: SkillService,
  window: WindowService,
  workspace: WorkspaceService,
};

export interface EventHandlers {
  onChatState?: (ev: ChatStateEvent) => void;
  onChatDelta?: (ev: ChatDeltaEvent) => void;
  onChatThoughtDelta?: (ev: ChatThoughtDeltaEvent) => void;
  onToolRead?: (ev: ToolReadEvent) => void;
  onSearchRead?: (ev: SearchReadEvent) => void;
  onSkillRead?: (ev: SkillReadEvent) => void;
  onSkillDraft?: (ev: SkillDraftEvent) => void;
  onBrowserRead?: (ev: BrowserReadEvent) => void;
  onBrowserStatus?: (ev: BrowserStatusEvent) => void;
  onHandoffAction?: (ev: HandoffActionEvent) => void;
  onChatDone?: (ev: ChatDoneEvent) => void;
  onChatError?: (ev: ChatErrorEvent) => void;
  onMediaStatus?: (ev: MediaStatusEvent) => void;
  onWorkspaceUpdated?: (ev: WorkspaceUpdatedEvent) => void;
  onHandoffUpdated?: (ev: HandoffUpdatedEvent) => void;
  onSkillsUpdated?: (ev: SkillsUpdatedEvent) => void;
  onGitProgress?: (ev: GitProgressEvent) => void;
}

export function subscribeEvents(handlers: EventHandlers): () => void {
  const unsubs: Array<() => void> = [];
  if (handlers.onChatState) {
    unsubs.push(Events.On(CodementorChatState, (ev) => handlers.onChatState?.(ev.data as ChatStateEvent)));
  }
  if (handlers.onChatDelta) {
    unsubs.push(Events.On(CodementorChatDelta, (ev) => handlers.onChatDelta?.(ev.data as ChatDeltaEvent)));
  }
  if (handlers.onChatThoughtDelta) {
    unsubs.push(
      Events.On(CodementorChatThoughtDelta, (ev) =>
        handlers.onChatThoughtDelta?.(ev.data as ChatThoughtDeltaEvent)
      )
    );
  }
  if (handlers.onToolRead) {
    unsubs.push(Events.On(CodementorChatToolRead, (ev) => handlers.onToolRead?.(ev.data as ToolReadEvent)));
  }
  if (handlers.onSearchRead) {
    unsubs.push(Events.On(CodementorChatSearchRead, (ev) => handlers.onSearchRead?.(ev.data as SearchReadEvent)));
  }
  if (handlers.onSkillRead) {
    unsubs.push(Events.On(CodementorChatSkillRead, (ev) => handlers.onSkillRead?.(ev.data as SkillReadEvent)));
  }
  if (handlers.onSkillDraft) {
    unsubs.push(Events.On(CodementorChatSkillDraft, (ev) => handlers.onSkillDraft?.(ev.data as SkillDraftEvent)));
  }
  if (handlers.onBrowserRead) {
    unsubs.push(Events.On(CodementorChatBrowserRead, (ev) => handlers.onBrowserRead?.(ev.data as BrowserReadEvent)));
  }
  if (handlers.onBrowserStatus) {
    unsubs.push(Events.On(CodementorBrowserStatus, (ev) => handlers.onBrowserStatus?.(ev.data as BrowserStatusEvent)));
  }
  if (handlers.onHandoffAction) {
    unsubs.push(
      Events.On(CodementorChatHandoffAction, (ev) =>
        handlers.onHandoffAction?.(ev.data as HandoffActionEvent)
      )
    );
  }
  if (handlers.onChatDone) {
    unsubs.push(Events.On(CodementorChatDone, (ev) => handlers.onChatDone?.(ev.data as ChatDoneEvent)));
  }
  if (handlers.onChatError) {
    unsubs.push(Events.On(CodementorChatError, (ev) => handlers.onChatError?.(ev.data as ChatErrorEvent)));
  }
  if (handlers.onMediaStatus) {
    unsubs.push(Events.On(CodementorMediaStatus, (ev) => handlers.onMediaStatus?.(ev.data as MediaStatusEvent)));
  }
  if (handlers.onWorkspaceUpdated) {
    unsubs.push(Events.On(CodementorWorkspaceUpdated, (ev) => handlers.onWorkspaceUpdated?.(ev.data as WorkspaceUpdatedEvent)));
  }
  if (handlers.onHandoffUpdated) {
    unsubs.push(Events.On(CodementorHandoffUpdated, (ev) => handlers.onHandoffUpdated?.(ev.data as HandoffUpdatedEvent)));
  }
  if (handlers.onSkillsUpdated) {
    unsubs.push(Events.On(CodementorSkillsUpdated, (ev) => handlers.onSkillsUpdated?.(ev.data as SkillsUpdatedEvent)));
  }
  if (handlers.onGitProgress) {
    unsubs.push(Events.On(CodementorGitProgress, (ev) => handlers.onGitProgress?.(ev.data as GitProgressEvent)));
  }
  return () => {
    for (const off of unsubs) {
      off();
    }
  };
}

export function extractErrorMessage(err: unknown): string {
  if (typeof err === 'string') return err;
  if (err && typeof err === 'object') {
    const anyErr = err as { message?: unknown; Message?: unknown };
    if (typeof anyErr.message === 'string' && anyErr.message.trim() !== '') {
      return anyErr.message;
    }
    if (typeof anyErr.Message === 'string' && anyErr.Message.trim() !== '') {
      return anyErr.Message;
    }
  }
  return '요청 처리 중 알 수 없는 오류가 발생했습니다.';
}

export function isPartialLegacyMigrationError(msg: string): boolean {
  return (msg || '').includes('ERR_LEGACY_MIGRATION_PARTIAL');
}

export interface SSHHostKeyPrompt {
  host: string;
  port: number;
  fingerprint: string;
  keyType: string;
}

export function parseSSHHostKeyPrompt(msg: string): SSHHostKeyPrompt | null {
  const marker = 'ERR_SSH_HOST_KEY_UNKNOWN|';
  const idx = (msg || '').indexOf(marker);
  if (idx < 0) return null;
  const rawJson = msg.slice(idx + marker.length).trim();
  try {
    const obj = JSON.parse(rawJson) as Partial<SSHHostKeyPrompt>;
    if (obj && obj.host && obj.fingerprint) {
      return {
        host: obj.host,
        port: obj.port || 22,
        fingerprint: obj.fingerprint,
        keyType: obj.keyType || 'ssh-ed25519',
      };
    }
  } catch {
    return null;
  }
  return null;
}
