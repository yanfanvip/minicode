import { Route, Router, useNavigate, useLocation } from '@solidjs/router';
import { createEffect, lazy, Suspense } from 'solid-js';
import { ServerProvider } from './context/server';
import { OnboardingProvider, useOnboarding } from './context/onboarding';
import { SessionProvider } from './context/session';
import { PlanProvider } from './context/plan';
import { NoteProvider } from './context/note';
import { CallGraphProvider } from './context/callgraph';
import { DocIndexProvider } from './context/docindex';
import { FileExplorerProvider } from './context/file-explorer';
import { NotificationProvider } from './context/notification';
import { ThemeProvider } from './context/theme';
import { MobileNavProvider } from './context/mobile-nav';
import { TerminalProvider } from './context/terminal';
import UpdateNotification from './components/update-notification';
import TerminalPanel from './components/terminal-panel';
import DocumentTitle from './components/document-title';
import { getWebRoot } from './lib/webroot';

const Home = lazy(() => import('./pages/home'));
const Chat = lazy(() => import('./pages/session'));
const PlanList = lazy(() => import('./pages/plan-list'));
const PlanDetail = lazy(() => import('./pages/plan-detail'));
const PlanTasksPage = lazy(() => import('./pages/plan-tasks'));
const TaskExecution = lazy(() => import('./pages/task-execution'));
const NotesPage = lazy(() => import('./pages/notes'));
const NoteDetailPage = lazy(() => import('./pages/note-detail'));
const CallGraphExplorer = lazy(() => import('./pages/callgraph'));
const DocIndexPage = lazy(() => import('./pages/docindex'));
const FilesPage = lazy(() => import('./pages/files'));
const SettingsLayout = lazy(() => import('./pages/settings/layout'));
const GeneralSettings = lazy(() => import('./pages/settings/general'));
const ModelsSettings = lazy(() => import('./pages/settings/models'));
const AboutSettings = lazy(() => import('./pages/settings/about'));
const MCPSettings = lazy(() => import('./pages/settings/mcp'));
const SkillsSettings = lazy(() => import('./pages/settings/skills'));
const Onboarding = lazy(() => import('./pages/onboarding'));
const CacheMonitoring = lazy(() => import('./pages/cache-monitoring'));

function RouteFallback() {
  return (
    <div class="flex-1 flex items-center justify-center text-[13px] text-zinc-500">
      加载中…
    </div>
  );
}

export default function App() {
  const base = getWebRoot();
  return (
    <Router root={AppWrapper} base={base || undefined}>
      <Route path="/onboarding" component={Onboarding} />
      <Route path="/" component={Home} />
      <Route path="/session/:id" component={Chat} />
      <Route path="/plan" component={PlanList} />
      <Route path="/plan/:id" component={PlanDetail} />
      <Route path="/plan/:id/tasks" component={PlanTasksPage} />
      <Route path="/task/:id" component={TaskExecution} />
      <Route path="/notes" component={NotesPage} />
      <Route path="/notes/:id" component={NoteDetailPage} />
      <Route path="/callgraph" component={CallGraphExplorer} />
      <Route path="/docindex" component={DocIndexPage} />
      <Route path="/files" component={FilesPage} />
      <Route path="/cache-monitoring" component={CacheMonitoring} />
      <Route path="/settings" component={SettingsLayout}>
        <Route path="/" component={GeneralSettings} />
        <Route path="/models" component={ModelsSettings} />
        <Route path="/mcp" component={MCPSettings} />
        <Route path="/skills" component={SkillsSettings} />
        <Route path="/about" component={AboutSettings} />
      </Route>
    </Router>
  );
}

function AppWrapper(props: { children?: any }) {
  return (
    <ServerProvider>
      <OnboardingProvider>
        <ThemeProvider>
          <MobileNavProvider>
          <SessionProvider>
            <PlanProvider>
              <NoteProvider>
                <CallGraphProvider>
                  <DocIndexProvider>
                    <FileExplorerProvider>
                    <NotificationProvider>
                      <TerminalProvider>
                      <OnboardingGate />
                      <DocumentTitle />
                      <div class="flex flex-col h-[100dvh] min-h-screen w-full max-w-full overflow-hidden bg-[color:var(--bg-base)] text-zinc-100 antialiased">
                        <div class="flex-1 min-h-0 overflow-hidden flex flex-col">
                          <Suspense fallback={<RouteFallback />}>
                            {props.children}
                          </Suspense>
                        </div>
                        <TerminalPanel />
                      </div>
                      </TerminalProvider>
                      <UpdateNotification />
                    </NotificationProvider>
                    </FileExplorerProvider>
                  </DocIndexProvider>
                </CallGraphProvider>
              </NoteProvider>
            </PlanProvider>
          </SessionProvider>
          </MobileNavProvider>
        </ThemeProvider>
      </OnboardingProvider>
    </ServerProvider>
  );
}

// OnboardingGate redirects first-run users (no provider configured) to the
// onboarding wizard. It renders nothing; it only runs the redirect effect.
function OnboardingGate() {
  const onboarding = useOnboarding();
  const navigate = useNavigate();
  const location = useLocation();
  createEffect(() => {
    if (!onboarding.loaded()) return;
    if (onboarding.dismissed()) return;
    if (onboarding.needsOnboarding() && location.pathname !== '/onboarding') {
      navigate('/onboarding', { replace: true });
    }
  });
  return null;
}
