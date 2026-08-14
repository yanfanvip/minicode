import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import { useServer } from './server';
import { joinWebRoot } from '../lib/webroot';

export type NotificationType =
  | 'task.started'
  | 'task.completed'
  | 'task.failed'
  | 'session.done'
  | 'session.error';

export interface Notification {
  id: string;
  type: NotificationType;
  /** Display title (task name or session title). */
  taskTitle: string;
  taskId: string;
  planId: string;
  sessionId?: string;
  timestamp: number;
  read: boolean;
}

interface NotificationContextValue {
  notifications: () => Notification[];
  unreadCount: () => number;
  markRead: (id: string) => void;
  markAllRead: () => void;
  clear: () => void;
}

const NotificationContext = createContext<NotificationContextValue>();

const INTERNAL_SESSION_TYPES = new Set([
  'plan',
  'breakdown',
  'note',
  'index',
  'callgraph',
  'search',
]);

/** Request browser notification permission, silently ignoring if denied. */
function requestNotificationPermission() {
  if (!('Notification' in window)) return;
  if (Notification.permission === 'default') {
    Notification.requestPermission().catch(() => {});
  }
}

/** Send a browser desktop notification. No-op if permission denied. */
function sendDesktopNotification(title: string, body: string) {
  if (!('Notification' in window)) return;
  if (Notification.permission === 'granted') {
    new Notification(title, { body, icon: joinWebRoot('/favicon.ico') });
  }
}

function isCodingSessionLoop(props: Record<string, any>): boolean {
  const sessionType = String(props.sessionType || '');
  const agent = String(props.agent || '');
  const title = String(props.title || '');
  // Plan kanban tasks already emit task.completed/failed; skip their build loops.
  if (title.startsWith('任务：')) return false;
  if (INTERNAL_SESSION_TYPES.has(sessionType)) return false;
  if (agent === 'plan' || agent === 'breakdown' || agent === 'note' || agent === 'index' || agent === 'callgraph' || agent === 'search') {
    return false;
  }
  // Coding page: build/chat (or legacy empty type).
  return sessionType === '' || sessionType === 'build' || sessionType === 'chat' || agent === 'build' || agent === 'chat';
}

export const NotificationProvider: ParentComponent = (props) => {
  const server = useServer();
  const [notifications, setNotifications] = createSignal<Notification[]>([]);
  const unreadCount = () => notifications().filter((n) => !n.read).length;

  const markRead = (id: string) => {
    setNotifications((prev) => prev.map((n) => (n.id === id ? { ...n, read: true } : n)));
  };

  const markAllRead = () => {
    setNotifications((prev) => prev.map((n) => ({ ...n, read: true })));
  };

  const clear = () => setNotifications([]);

  const pushNotification = (notif: Notification, desktopTitle?: string, desktopBody?: string) => {
    setNotifications((prev) => [notif, ...prev].slice(0, 50));
    if (desktopTitle && desktopBody) {
      sendDesktopNotification(desktopTitle, desktopBody);
    }
  };

  // Request notification permission on first user interaction
  if (typeof window !== 'undefined') {
    const handler = () => { requestNotificationPermission(); window.removeEventListener('click', handler); };
    window.addEventListener('click', handler, { once: true });
  }

  // Listen for task + coding-session completion SSE events
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last) return;

    if (last.type === 'task.started' || last.type === 'task.completed' || last.type === 'task.failed') {
      const props = last.properties as Record<string, any> | undefined;
      if (!props?.id || !props?.planId) return;

      // Coding-page build tasks emit both task.completed (via autoCompleteTask)
      // and loop.done (via loop.go defer). Skip task.* events for coding loop
      // tasks to avoid duplicate notifications — loop.done handles them.
      if (last.type === 'task.completed' || last.type === 'task.failed') {
        const title = String(props.title || '');
        if (title.startsWith('任务：')) return;
      }

      const notif: Notification = {
        id: `notif-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
        type: last.type as NotificationType,
        taskTitle: props.title || props.id,
        taskId: props.id,
        planId: props.planId,
        timestamp: Date.now(),
        read: false,
      };

      if (last.type === 'task.completed') {
        pushNotification(notif, '任务已完成', `任务「${props.title || props.id}」已完成`);
      } else if (last.type === 'task.failed') {
        pushNotification(notif, '任务失败', `任务「${props.title || props.id}」执行失败`);
      } else {
        pushNotification(notif);
      }
      return;
    }

    if (last.type !== 'loop.done') return;
    const props = last.properties as Record<string, any> | undefined;
    if (!props?.sessionId || !isCodingSessionLoop(props)) return;

    const reason = String(props.reason || '');
    const failed = reason === 'error' || reason === 'aborted' || reason === 'thinking-overflow';
    const title = String(props.title || '').trim() || '编码会话';
    const notif: Notification = {
      id: `notif-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      type: failed ? 'session.error' : 'session.done',
      taskTitle: title,
      taskId: '',
      planId: '',
      sessionId: String(props.sessionId),
      timestamp: Date.now(),
      read: false,
    };

    if (failed) {
      const label = reason === 'aborted' ? '已取消' : '出错结束';
      pushNotification(notif, `会话${label}`, `「${title}」${label}`);
    } else {
      pushNotification(notif, '会话已完成', `「${title}」已结束`);
    }
  }));

  const value: NotificationContextValue = {
    notifications,
    unreadCount,
    markRead,
    markAllRead,
    clear,
  };

  return (
    <NotificationContext.Provider value={value}>
      {props.children}
    </NotificationContext.Provider>
  );
};

export function useNotifications() {
  const ctx = useContext(NotificationContext);
  if (!ctx) throw new Error('useNotifications must be used within NotificationProvider');
  return ctx;
}
