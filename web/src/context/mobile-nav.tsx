import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createEffect, createSignal, onCleanup, onMount } from 'solid-js';

interface MobileNavContextValue {
  isMobile: () => boolean;
  sidebarOpen: () => boolean;
  openSidebar: () => void;
  closeSidebar: () => void;
  toggleSidebar: () => void;
}

const MobileNavContext = createContext<MobileNavContextValue>();

const MOBILE_QUERY = '(max-width: 767px)';

export const MobileNavProvider: ParentComponent = (props) => {
  const [isMobile, setIsMobile] = createSignal(false);
  const [sidebarOpen, setSidebarOpen] = createSignal(false);

  onMount(() => {
    const mq = window.matchMedia(MOBILE_QUERY);
    const update = () => {
      setIsMobile(mq.matches);
      if (!mq.matches) setSidebarOpen(false);
    };
    update();
    mq.addEventListener('change', update);
    onCleanup(() => mq.removeEventListener('change', update));
  });

  createEffect(() => {
    if (typeof document === 'undefined') return;
    document.body.style.overflow = isMobile() && sidebarOpen() ? 'hidden' : '';
  });

  const value: MobileNavContextValue = {
    isMobile,
    sidebarOpen,
    openSidebar: () => setSidebarOpen(true),
    closeSidebar: () => setSidebarOpen(false),
    toggleSidebar: () => setSidebarOpen((v) => !v),
  };

  return (
    <MobileNavContext.Provider value={value}>
      {props.children}
    </MobileNavContext.Provider>
  );
};

export function useMobileNav() {
  const ctx = useContext(MobileNavContext);
  if (!ctx) throw new Error('useMobileNav must be used within MobileNavProvider');
  return ctx;
}
