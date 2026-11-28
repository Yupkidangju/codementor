import { Events } from '@wailsio/runtime';
import {
  ChatService,
  ConfigSecretService,
  HandoffService,
  WindowService,
  WorkspaceService,
} from '../../bindings/codementor/internal/app/index.js';
import type {
  ChatDeltaEvent,
  ChatDoneEvent,
  ChatErrorEvent,
  ChatStateEvent,
  ChatThoughtDeltaEvent,
  HandoffActionEvent,
  HandoffUpdatedEvent,
  MediaStatusEvent,
  ToolReadEvent,
  WorkspaceUpdatedEvent,
} from '../../bindings/codementor/internal/app/index.js';
import {
  CodementorChatDelta,
  CodementorChatDone,
  CodementorChatError,
  CodementorChatHandoffAction,
  CodementorChatState,
  CodementorChatThoughtDelta,
  CodementorChatToolRead,
  CodementorHandoffUpdated,
  CodementorMediaStatus,
  CodementorWorkspaceUpdated,
} from '../../bindings/events/index.js';

export type DrawerID = 'none' | 'files' | 'handoff' | 'sessions' | 'settings';

export const bridge = {
  chat: ChatService,
  config: ConfigSecretService,
  handoff: HandoffService,
  window: WindowService,
  workspace: WorkspaceService,
};

export interface EventHandlers {
  onChatState?: (ev: ChatStateEvent) => void;
  onChatDelta?: (ev: ChatDeltaEvent) => void;
  onChatThoughtDelta?: (ev: ChatThoughtDeltaEvent) => void;
  onToolRead?: (ev: ToolReadEvent) => void;
  onHandoffAction?: (ev: HandoffActionEvent) => void;
  onChatDone?: (ev: ChatDoneEvent) => void;
  onChatError?: (ev: ChatErrorEvent) => void;
  onMediaStatus?: (ev: MediaStatusEvent) => void;
  onWorkspaceUpdated?: (ev: WorkspaceUpdatedEvent) => void;
  onHandoffUpdated?: (ev: HandoffUpdatedEvent) => void;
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
