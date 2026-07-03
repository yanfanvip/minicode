import { Route, Router, useNavigate, useLocation } from '@solidjs/router';
import { createEffect } from 'solid-js';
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
import Home from './pages/home';
import Chat from './pages/session';
import PlanList from './pages/plan-list';
import PlanDetail from './pages/plan-detail';
import PlanTasksPage from './pages/plan-tasks';
import TaskExecution from './pages/task-execution';
import NotesPage from './pages/notes';
import NoteDetailPage from './pages/note-detail';
import CallGraphExplorer from './pages/callgraph';
import DocIndexPage from './pages/docindex';
import FilesPage from './pages/files';
import SettingsLayout from './pages/settings/layout';
import GeneralSettings from './pages/settings/general';
import ModelsSettings from './pages/settings/models';
import AboutSettings from './pages/settings/about';
import MCPSettings from './pages/settings/mcp';
import Onboarding from './pages/onboarding';
import CacheMonitoring from './pages/cache-monitoring';
import { getWebRoot } from './lib/webroot';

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
                          {props.children}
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