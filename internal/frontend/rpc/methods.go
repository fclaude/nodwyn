package rpc

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/frontend/run"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/prim"
)

// handler answers one RPC method whose parameters are P. Every handler in
// methodTable runs with s.mu held and with the client already past hello, so
// none of them repeats those checks.
type handler[P any] func(*server, P, *peer) (any, *rpcError)

// method is one RPC method: how a request for it is answered, and the types of
// its parameters and its result, which the wire schema describes (WireSchema).
type method struct {
	call           func(*server, json.RawMessage, *peer) (any, *rpcError)
	params, result reflect.Type
}

// serve is the method that handle answers, with a result of type R. The names
// a request may give, and those it must, are the fields of P.
func serve[R, P any](handle handler[P]) method {
	return method{
		call: func(s *server, raw json.RawMessage, client *peer) (any, *rpcError) {
			var p P
			if err := params(raw, &p); err != nil {
				return nil, err
			}
			return handle(s, p, client)
		},
		params: reflect.TypeFor[P](),
		result: reflect.TypeFor[R](),
	}
}

// methodTable is every method but hello: the one place a method's name is
// given its handler, its parameters and its result. hello advertises its names
// and the wire schema is generated from it.
var methodTable = map[string]method{
	"run.start":                    serve[runResult]((*server).runStart),
	"run.info":                     serve[run.State]((*server).runInfo),
	"run.stop":                     serve[struct{}]((*server).runStop),
	"run.resume":                   serve[runResult]((*server).runResume),
	"session.policy.read":          serve[inspectionStarted]((*server).policyRead),
	"session.policy.write":         serve[inspectionStarted]((*server).policyWrite),
	"session.answer":               serve[struct{}]((*server).answer),
	"session.secret":               serve[struct{}]((*server).answerSecret),
	"session.binding.create":       serve[struct{}]((*server).createBinding),
	"session.approve_all":          serve[struct{}]((*server).approveAll),
	"session.watch":                serve[[]sessionState]((*server).subscribeState),
	"session.showing":              serve[struct{}]((*server).showing),
	"session.list":                 serve[[]sessionInfo]((*server).list),
	"attention.list":               serve[[]attentionItem]((*server).attentionList),
	"notes.read":                   serve[notesResult]((*server).notesRead),
	"index.status":                 serve[core.IndexInfo]((*server).indexStatus),
	"index.forget":                 serve[struct{}]((*server).indexForget),
	"hosts.project.list":           serve[[]string]((*server).projectHosts),
	"hosts.project.remove":         serve[struct{}]((*server).removeProjectHost),
	"trust.read":                   serve[trustState]((*server).trustRead),
	"trust.set":                    serve[trustState]((*server).trustSet),
	"session.notes.write":          serve[inspectionStarted]((*server).notesWrite),
	"models.status":                serve[[]modelStatus]((*server).modelsStatus),
	"models.offered":               serve[[]string]((*server).modelsOffered),
	"models.published":             serve[*publishedModel]((*server).modelsPublished),
	"keychain.status":              serve[keychainStatus]((*server).keychainInfo),
	"keychain.create":              serve[keychainStatus]((*server).keychainCreate),
	"keychain.unlock":              serve[keychainStatus]((*server).keychainUnlock),
	"keychain.passphrase":          serve[keychainStatus]((*server).keychainPassphrase),
	"credentials.list":             serve[credentialsResult]((*server).credentialList),
	"credentials.add":              serve[credentialsResult]((*server).credentialAdd),
	"credentials.replace":          serve[credentialsResult]((*server).credentialReplace),
	"credentials.remove":           serve[credentialRemoved]((*server).credentialRemove),
	"credentials.bind":             serve[credentialsResult]((*server).credentialBind),
	"credentials.unbind":           serve[credentialsResult]((*server).credentialUnbind),
	"credentials.authorize":        serve[authorizationInfo]((*server).authorize),
	"credentials.authorize.finish": serve[authorizationInfo]((*server).finishAuthorization),
	"settings.read":                serve[settingsResult]((*server).settingsRead),
	"settings.control.write":       serve[settingsResult]((*server).controlWrite),
	"settings.provider.write":      serve[settingsResult]((*server).providerWrite),
	"settings.provider.remove":     serve[settingsResult]((*server).providerRemove),
	"settings.model.write":         serve[settingsResult]((*server).modelWrite),
	"settings.model.remove":        serve[settingsResult]((*server).modelRemove),
	"models.test":                  serve[testResult]((*server).modelTest),
	"settings.docs.write":          serve[settingsResult]((*server).docsWrite),
	"settings.write":               serve[settingsResult]((*server).settingsWrite),
	"workspace.list":               serve[[]workspaceInfo]((*server).workspaceList),
	"workspace.forgotten":          serve[[]string]((*server).workspaceForgotten),
	"folder.list":                  serve[folderListResult]((*server).folderList),
	"workspace.active":             serve[workspaceActiveResult]((*server).workspaceActive),
	"newtask.last":                 serve[config.NewTaskChoices]((*server).newTaskLast),
	"workspace.save":               serve[workspaceInfo]((*server).workspaceSave),
	"workspace.remove":             serve[struct{}]((*server).workspaceRemove),
	"versions.list":                serve[[]prim.Version]((*server).versionList),
	"versions.diff":                serve[versionDiffResult]((*server).versionDiff),
	"document.preview":             serve[documentPreview]((*server).documentPreview),
	"session.restore":              serve[inspectionStarted]((*server).restore),
	"session.undo_turn":            serve[inspectionStarted]((*server).undoTurn),
	"session.attach":               serve[log.Attach]((*server).attach),
	"mcp.list":                     serve[[]config.MCPServer]((*server).mcpList),
	"mcp.inspect":                  serve[mcpInspection]((*server).mcpInspect),
	"mcp.save":                     serve[config.MCPServer]((*server).mcpSave),
	"mcp.approve":                  serve[config.MCPServer]((*server).mcpApprove),
	"mcp.remove":                   serve[struct{}]((*server).mcpRemove),
	"mcp.runtime":                  serve[mcpRuntime]((*server).mcpRuntime),
	"mcp.pull":                     serve[mcpPulled]((*server).mcpPull),
	"session.open":                 serve[sessionDetails]((*server).openSession),
	"worktree.open":                serve[sessionDetails]((*server).openWorktree),
	"worktree.diff":                serve[worktreeDiffResult]((*server).worktreeDiff),
	"worktree.review":              serve[struct{}]((*server).worktreeReview),
	"session.resume":               serve[sessionDetails]((*server).resume),
	"session.model.set":            serve[core.ModelState]((*server).model),
	"session.judge.set":            serve[core.JudgeState]((*server).judge),
	"session.limits.set":           serve[budget.Task]((*server).limitsSet),
	"session.info":                 serve[sessionDetails]((*server).info),
	"session.totals":               serve[core.SessionTotals]((*server).totals),
	"spend.read":                   serve[core.SpendSince]((*server).spendRead),
	"schedule.next":                serve[scheduleState]((*server).nextSchedule),
	"schedule.read":                serve[scheduleState]((*server).readSchedule),
	"schedule.set":                 serve[scheduleState]((*server).setSchedule),
	"schedule.pause":               serve[scheduleState]((*server).pauseSchedule),
	"schedule.run":                 serve[scheduleState]((*server).runSchedule),
	"startup.read":                 serve[startupState]((*server).startupRead),
	"startup.write":                serve[startupState]((*server).startupWrite),
	"session.close":                serve[struct{}]((*server).closeSession),
	"session.rename":               serve[struct{}]((*server).rename),
	"session.archive":              serve[struct{}]((*server).archive),
	"session.delete":               serve[struct{}]((*server).deleteSession),
	"session.abort":                serve[struct{}]((*server).abort),
	"session.unsubscribe":          serve[struct{}]((*server).unsubscribeSession),
	"session.eval":                 serve[struct{}]((*server).eval),
	"session.send":                 serve[struct{}]((*server).send),
	"session.run":                  serve[runResult]((*server).runSession),
	"session.subscribe":            serve[subscription]((*server).subscribe),
	"log.read":                     serve[core.LogPage]((*server).readLog),
	"conversation.search":          serve[core.ConversationSearch]((*server).searchConversation),
	"log.context":                  serve[core.LogContext]((*server).readContext),
	"log.runs":                     serve[core.RunPage]((*server).readRuns),
	"host.list":                    serve[[]hostInfo](fromHere((*server).hostList)),
	"host.link":                    serve[hostInfo](fromHere((*server).hostLink)),
	"host.unlink":                  serve[hostUnlinkResult](fromHere((*server).hostUnlink)),
	"host.connect":                 serve[struct{}](fromHere((*server).hostConnect)),
	"host.attach":                  serve[json.RawMessage](fromHere((*server).hostAttach)),
}

// helloMethod is the handshake, answered before any other method and without
// s.mu. It is apart from methodTable, whose names it answers with.
var helloMethod = serve[helloResult]((*server).hello)

// methods are the names hello advertises.
var methods = slices.Sorted(maps.Keys(methodTable))
