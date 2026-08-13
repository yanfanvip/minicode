import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import { useServer } from './server';
import { joinWebRoot } from '../lib/webroot';

export interface Notification {
  id: string;
  type: 'task.started' | 'task.completed' | 'task.failed';
  taskTitle: string;
  taskId: string;
  planId: string;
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

  // Request notification permission on first user interaction
  if (typeof window !== 'undefined') {
    const handler = () => { requestNotificationPermission(); window.removeEventListener('click', handler); };
    window.addEventListener('click', handler, { once: true });
  }

  // Listen for task state change SSE events
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last) return;
    if (last.type !== 'task.started' && last.type !== 'task.completed' && last.type !== 'task.failed') return;

    const props = last.properties as Record<string, any> | undefined;
    if (!props?.id || !props?.planId) return;

    const notif: Notification = {
      id: `notif-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      type: last.type as Notification['type'],
      taskTitle: props.title || props.id,
      taskId: props.id,
      planId: props.planId,
      timestamp: Date.now(),
      read: false,
    };

    setNotifications((prev) => [notif, ...prev].slice(0, 50));

    // Desktop notification for task completion
    if (last.type === 'task.completed') {
      sendDesktopNotification('任务已完成', `任务「${props.title || props.id}」已完成`);
    } else if (last.type === 'task.failed') {
      sendDesktopNotification('任务失败', `任务「${props.title || props.id}」执行失败`);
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
