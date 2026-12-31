// The one door to Go: generated Wails bindings plus typed event subscriptions.
import { Events } from '@wailsio/runtime'
import { Backend } from '../bindings/github.com/dlebee/ask-shalom-poc/app/internal/backend'
import * as Ev from '../bindings/events'

export { Backend }
export type {
  AgentOverview, AgentView, AppInfo, AskView, ChatEntry, ConfigFile, Conversation, CreateAgentRequest, Drop, FileAt, FileView, PaneOutput,
  CallStats, PaneRef, ProgramChoice, Renamed, Route, SessionCard, SessionView, Settings, StatsBar, StatsProgram, StatsRow, StatsView, SignInState, TargetView, Terminal, Timing, Transcript, VoiceExtras, VoiceLoad, VoiceSettings, VoiceSetup, VoiceState,
} from '../bindings/github.com/dlebee/ask-shalom-poc/app/internal/backend'
export type { Place as PagePlace, State as PageState } from '../bindings/github.com/dlebee/ask-shalom-poc/app/internal/browser'
export type { Dir as FolderDir, Entry as FolderEntry, View as FolderView } from '../bindings/github.com/dlebee/ask-shalom-poc/app/internal/folder'
export type { Device, List as DeviceList } from '../bindings/github.com/dlebee/ask-shalom-poc/app/internal/simulator'
export type { State as VaultState } from '../bindings/github.com/dlebee/ask-shalom-poc/app/internal/vault'
export type { Size } from '../bindings/github.com/dlebee/ask-shalom-poc/api/v1'
export type { File } from '../bindings/github.com/dlebee/ask-shalom-poc/files'
export type { Message, Model, ModelPick, Used, Workspace } from '../bindings/github.com/dlebee/ask-shalom-poc/session'
export type { Health, Host, Ref } from '../bindings/github.com/dlebee/ask-shalom-poc/target'
export type { Server as ModelServer } from '../bindings/github.com/dlebee/ask-shalom-poc/target/local/openmodels'

export function on<T>(name: string, cb: (data: T) => void): () => void {
  return Events.On(name as never, (e: { data: unknown }) => cb(e.data as T))
}

export const EV = Ev
