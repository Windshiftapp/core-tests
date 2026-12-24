package tests

// EnforcedPrefixes lists path prefixes that TestRouteClassification holds
// to the classification rule. A route whose Path starts with any of these
// prefixes must be present in MatrixRoutes or in RouteClassificationExemptions.
//
// The list grows incrementally — each new prefix is an explicit policy
// decision to bring that resource family under matrix coverage. Slice 4
// starts with /api/items only.
var EnforcedPrefixes = []string{
	"/api/items",
	"/api/comments",
	"/api/attachments",
	"/api/links",
}

// RouteClassificationExemption excludes a single registered route from the
// classification requirement. Reason is mandatory and surfaces in code
// review — every entry here must justify its place. Prefer adding a real
// MatrixRoute entry over a new exemption.
//
// Placeholder names are normalized at compare time, so `{id}` here matches
// a registered `{itemId}` (and vice versa). Use whichever name reads most
// naturally for the resource.
type RouteClassificationExemption struct {
	Method string
	Path   string // including the /api or /rest/api/v1 prefix
	Reason string
}

// RouteClassificationExemptions enumerates routes intentionally not in
// MatrixRoutes. Each entry must justify why with a durable reason — not a
// TODO marker. New routes should default to a MatrixRoute classification;
// add to this list only when the route genuinely doesn't fit any policy
// class.
var RouteClassificationExemptions = []RouteClassificationExemption{
	{Method: "GET", Path: "/api/v2/workspaces/{workspace_id}/http-capabilities/{capability_id}", Reason: "Workspace-owned details only; TestWorkspaceHTTPCapabilities checks foreign and inherited requests."},
	{Method: "GET", Path: "/api/v2/workspaces/{workspace_id}/http-capabilities", Reason: "Workspace administration plus both action grants; TestWorkspaceHTTPCapabilities verifies exact denials and inherited visibility."},
	{Method: "POST", Path: "/api/v2/workspaces/{workspace_id}/http-capabilities", Reason: "Combined workspace and action grants plus secret ownership; TestWorkspaceHTTPCapabilities."},
	{Method: "PUT", Path: "/api/v2/workspaces/{workspace_id}/http-capabilities/{capability_id}", Reason: "Combined workspace and action grants plus client and secret ownership; TestWorkspaceHTTPCapabilities."},
	{Method: "DELETE", Path: "/api/v2/workspaces/{workspace_id}/http-capabilities/{capability_id}", Reason: "Combined workspace and action grants plus client ownership; TestWorkspaceHTTPCapabilities."},
	{Method: "GET", Path: "/api/v2/items/groups", Reason: "Filters rows by accessible workspaces and hides private collections with 404; TestItemGroupsVisibility covers summaries and continuation reads."},
	{Method: "GET", Path: "/rest/api/v2/items/groups", Reason: "Same filtered item visibility as the session operation plus items:read; TestItemGroupsVisibility covers scope and collection denials."},
	{Method: "POST", Path: "/api/v2/workspaces/{workspace_id}/test-cases/bulk", Reason: "test.manage plus tests:write bearer scope; bounded batch and preflight boundary denials are exercised by TestAgentQABulkPreflightAndPerItemResults and TestAgentQAAuthoringDenialsHaveNoSideEffects."},
	{Method: "POST", Path: "/rest/api/v2/workspaces/{workspace_id}/test-cases/bulk", Reason: "Shares the cookie route test.manage gate; token scope and exact denial contracts are covered by the AgentQA authorization tests."},
	{Method: "GET", Path: "/api/v2/workspaces/{workspace_id}/test-coverage/items/{item_id}", Reason: "Combined test.view and item.view gates, scoped to one workspace; coverage boundary and exact denial tests live in TestAgentQAItemCoverageReportsExplicitCriteria and TestAgentQAAuthoringDenialsHaveNoSideEffects."},
	{Method: "GET", Path: "/rest/api/v2/workspaces/{workspace_id}/test-coverage/items/{item_id}", Reason: "Combined test.view and item.view plus tests:read token scope; exact denial exercised by the AgentQA authorization tests."},
	{Method: "GET", Path: "/api/v2/workspaces/{workspace_id}/test-reports/effectiveness", Reason: "test.view workspace report, not an item-visibility class; TestAgentQAEffectivenessIncludesEvidenceAndZeroExecutions and AgentQA authorization tests cover results, filters and denials."},
	{Method: "GET", Path: "/rest/api/v2/workspaces/{workspace_id}/test-reports/effectiveness", Reason: "test.view plus tests:read bearer scope; report data and exact denials are exercised by the AgentQA HTTP tests."},
	{Method: "GET", Path: "/api/v2/board-publications", Reason: "Owner-filtered metadata inventory rather than workspace membership; ownership denial and retained inventory covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation and TestBoardGovernancePublishingPermissionDoesNotGrantCrossOwnerSharing."},
	{Method: "GET", Path: "/rest/api/v2/board-publications", Reason: "Same owner-filtered publication application and canonical collections:read transport scope as the session operation."},
	{Method: "GET", Path: "/api/v2/admin/board-publications", Reason: "System-admin-only metadata inventory; exact ordinary-user denial covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "GET", Path: "/rest/api/v2/admin/board-publications", Reason: "Same system-admin application gate and canonical collections:read transport scope as the session operation."},
	{Method: "GET", Path: "/api/v2/board-publications/{collection_id}", Reason: "Owner or system-admin publication management; exact cross-owner denial covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "GET", Path: "/rest/api/v2/board-publications/{collection_id}", Reason: "Same owner/admin application and canonical collections:read transport scope as the session operation."},
	{Method: "PUT", Path: "/api/v2/board-publications/{collection_id}", Reason: "Atomic owner/admin publication policy operation, covered by TestBoardGovernanceAtomicAudienceAndStaleRevision and TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "PUT", Path: "/rest/api/v2/board-publications/{collection_id}", Reason: "Same atomic owner/admin application and canonical collections:write transport scope as the session operation."},
	{Method: "GET", Path: "/api/v2/board-publications/{collection_id}/history", Reason: "Resource-scoped generic audit history; exact unauthorized disclosure denial covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "GET", Path: "/rest/api/v2/board-publications/{collection_id}/history", Reason: "Same owner/admin audit projection and canonical collections:read transport scope as the session operation."},
	{Method: "POST", Path: "/api/v2/board-publications/{collection_id}/revoke", Reason: "System-admin publication lock, not workspace permission; lifecycle and exact denial covered by TestBoardGovernanceRevokeAndUnlockNeverRepublish and TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "POST", Path: "/rest/api/v2/board-publications/{collection_id}/revoke", Reason: "Same system-admin lock application and canonical collections:write transport scope as the session operation."},
	{Method: "POST", Path: "/api/v2/board-publications/{collection_id}/allow-republish", Reason: "System-admin lock removal with no implicit publication; covered by TestBoardGovernanceRevokeAndUnlockNeverRepublish."},
	{Method: "POST", Path: "/rest/api/v2/board-publications/{collection_id}/allow-republish", Reason: "Same system-admin unlock application and canonical collections:write transport scope as the session operation."},
	{Method: "GET", Path: "/api/v2/channels/{channel_id}/board-placements", Reason: "Channel-manager ownership, not workspace membership; exact unauthorized denial covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "GET", Path: "/rest/api/v2/channels/{channel_id}/board-placements", Reason: "Same channel-manager application and canonical collections:read transport scope as the session operation."},
	{Method: "POST", Path: "/api/v2/channels/{channel_id}/board-placements", Reason: "Requires authority over portal and source; denied linking covered by TestBoardPlacementPortalManagerCanNarrowButCannotBroadenOrPublishSource and TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "POST", Path: "/rest/api/v2/channels/{channel_id}/board-placements", Reason: "Same two-resource linking application and canonical collections:write transport scope as the session operation."},
	{Method: "PUT", Path: "/api/v2/channels/{channel_id}/board-placements/{placement_id}", Reason: "Existing portal managers may narrow placement policies but not broaden them; covered by TestBoardPlacementPortalManagerCanNarrowButCannotBroadenOrPublishSource."},
	{Method: "PUT", Path: "/rest/api/v2/channels/{channel_id}/board-placements/{placement_id}", Reason: "Same scoped placement application and canonical collections:write transport scope as the session operation."},
	{Method: "DELETE", Path: "/api/v2/channels/{channel_id}/board-placements/{placement_id}", Reason: "Portal-manager unlink preserves source; revision and source invariants covered by TestBoardPlacementPortalManagerCanNarrowButCannotBroadenOrPublishSource."},
	{Method: "DELETE", Path: "/rest/api/v2/channels/{channel_id}/board-placements/{placement_id}", Reason: "Same scoped unlink application and canonical collections:write transport scope as the session operation."},
	{Method: "GET", Path: "/api/v2/channels/{channel_id}/experience", Reason: "Portal-manager presentation configuration; round-trip contract covered by TestPortalExperienceLayoutRoundTripPreservesAccessAndBranding."},
	{Method: "GET", Path: "/rest/api/v2/channels/{channel_id}/experience", Reason: "Same portal-manager application and canonical collections:read transport scope as the session operation."},
	{Method: "PUT", Path: "/api/v2/channels/{channel_id}/experience", Reason: "Portal-manager revisioned presentation configuration; stale saves and preservation covered by TestPortalExperienceLayoutRoundTripPreservesAccessAndBranding."},
	{Method: "PUT", Path: "/rest/api/v2/channels/{channel_id}/experience", Reason: "Same portal-manager application and canonical collections:write transport scope as the session operation."},
	{Method: "GET", Path: "/api/v2/portal/{slug}/experience", Reason: "Customer-facing policy-filtered module metadata rather than internal workspace access; exercised by composable-boards.spec.ts."},
	{Method: "GET", Path: "/api/v2/portal/{slug}/boards/{placement_id}", Reason: "Composed portal, board, and placement audiences with resource-scoped customer sessions; success, cross-portal masking and backend-session denial covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "GET", Path: "/api/v2/portal/{slug}/boards/{placement_id}/items/{key}", Reason: "Read-only external projection under composed placement admission; exact customer-login denial covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation."},
	{Method: "GET", Path: "/api/v2/portal/{slug}/boards/{placement_id}/attachments/{id}/download", Reason: "Contextual attachment admission plus external item membership and visibility; denials covered by TestBoardPublicationPortalOnlyLifecycleAndContextIsolation and TestPublicBoardAttachmentVisibilityChangeRevokesDownload."},
	{Method: "POST", Path: "/api/v2/auth/passkey/start", Reason: "Public, CSRF-protected and IP-rate-limited staff WebAuthn challenge. Ownership and password-first denial covered by TestDiscoverablePasskeyLogin."},
	{Method: "POST", Path: "/api/v2/auth/passkey/complete", Reason: "Public staff WebAuthn verification creates a session only after owned-credential verification. Replay and policy denial covered by TestDiscoverablePasskeyLogin."},
	{Method: "GET", Path: "/api/v2/customer-access/{kind}/{id}/policy", Reason: "Resource-specific channel-manager or board-publisher policy; persistence and auth denial covered by TestCustomerBoardPolicyProtectsEveryReadSurfaceWithoutBackendBypass."},
	{Method: "PUT", Path: "/api/v2/customer-access/{kind}/{id}/policy", Reason: "Resource-specific channel-manager or board-publisher policy; persistence and auth denial covered by TestCustomerBoardPolicyProtectsEveryReadSurfaceWithoutBackendBypass."},
	{Method: "GET", Path: "/api/v2/customer-access/{kind}/{slug}/status", Reason: "Public data-free customer admission status; backend bypass denial covered by TestCustomerBoardPolicyProtectsEveryReadSurfaceWithoutBackendBypass."},
	{Method: "POST", Path: "/api/v2/customer-access/{kind}/{slug}/auth/request", Reason: "Public customer-only email login with enumeration-safe response and independent organisation policy."},
	{Method: "POST", Path: "/api/v2/customer-access/{kind}/{slug}/auth/verify", Reason: "Public single-use board customer login; hashed resource-bound token behavior covered by TestCustomerResourceCredentialsAreHashedBoundSingleUseAndExpire."},
	{Method: "POST", Path: "/api/v2/customer-access/{kind}/{slug}/auth/passkey/start", Reason: "Public customer credential challenge, not a backend principal operation."},
	{Method: "POST", Path: "/api/v2/customer-access/{kind}/{slug}/auth/passkey/complete", Reason: "Public customer credential verification with current customer admission checks, not backend authentication."},
	{Method: "POST", Path: "/api/v2/customer-access/{kind}/{slug}/auth/logout", Reason: "Public revocation of the caller's isolated customer cookie; internal sessions are unaffected."},
	{Method: "GET", Path: "/api/v2/admin/audit-logs", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/audit-logs", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/admin/audit-logs/since", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/audit-logs/since", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/admin/api-tokens", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/api-tokens", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "DELETE", Path: "/api/v2/admin/api-tokens/{token_id}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "DELETE", Path: "/rest/api/v2/admin/api-tokens/{token_id}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/admin/object-translations/definitions", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/object-translations/definitions", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/admin/object-translations/orphans", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/object-translations/orphans", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/admin/object-translations/canonical-differences", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/object-translations/canonical-differences", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/admin/object-translations/{object_type}/{object_id}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/rest/api/v2/admin/object-translations/{object_type}/{object_id}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "POST", Path: "/api/v2/admin/object-translations/resolve", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "POST", Path: "/rest/api/v2/admin/object-translations/resolve", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "PUT", Path: "/api/v2/admin/object-translations/{object_type}/{object_id}/{field}/{locale}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "PUT", Path: "/rest/api/v2/admin/object-translations/{object_type}/{object_id}/{field}/{locale}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "DELETE", Path: "/api/v2/admin/object-translations/{object_type}/{object_id}/{field}/{locale}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "DELETE", Path: "/rest/api/v2/admin/object-translations/{object_type}/{object_id}/{field}/{locale}", Reason: "System-admin and per-operation bearer scope denials are covered by TestAdminBearerEndpointDenials; persistence and audit contracts by TestV2AdminBearerTranslations and TestV2AdminBearerTokensAndAudit."},
	{Method: "GET", Path: "/api/v2/workspaces/{workspace_id}/milestones/{milestone_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "PATCH", Path: "/api/v2/workspaces/{workspace_id}/milestones/{milestone_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "DELETE", Path: "/api/v2/workspaces/{workspace_id}/milestones/{milestone_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "GET", Path: "/api/v2/workspaces/{workspace_id}/iterations/{iteration_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "PATCH", Path: "/api/v2/workspaces/{workspace_id}/iterations/{iteration_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "DELETE", Path: "/api/v2/workspaces/{workspace_id}/iterations/{iteration_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "GET", Path: "/rest/api/v2/workspaces/{workspace_id}/milestones/{milestone_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "PATCH", Path: "/rest/api/v2/workspaces/{workspace_id}/milestones/{milestone_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "DELETE", Path: "/rest/api/v2/workspaces/{workspace_id}/milestones/{milestone_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "GET", Path: "/rest/api/v2/workspaces/{workspace_id}/iterations/{iteration_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "PATCH", Path: "/rest/api/v2/workspaces/{workspace_id}/iterations/{iteration_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "DELETE", Path: "/rest/api/v2/workspaces/{workspace_id}/iterations/{iteration_id}", Reason: "workspace ownership, item token scopes, and separate global authority covered by TestV2WorkspacePlanningItemScopes"},
	{Method: "GET", Path: "/api/v2/query-language/catalog", Reason: "authenticated completion metadata with no workspace-specific authorization target"},
	{Method: "GET", Path: "/api/v2/query-language/values", Reason: "multi-workspace completion search returns only caller-visible catalog values rather than exposing one workspace-scoped resource"},
	// Multi-workspace filtered list endpoints. These do not return 404 on
	// permission denial — they return 200 with a result list filtered by
	// the caller's workspace memberships. The matrix's exact-status model
	// doesn't capture this semantics cleanly; covered by Go integration
	// tests (TestItemListFiltering in permission_isolation_test.go) and
	// E2E specs (permissions-cross-workspace.spec.ts) instead.
	{Method: "GET", Path: "/api/items", Reason: "multi-workspace filtered list — 200 with filtered results, not 404"},
	{Method: "GET", Path: "/api/v2/items/search", Reason: "multi-workspace filtered search; exact filtered results and totals covered by TestV2ItemSearch"},
	{Method: "GET", Path: "/api/items/backlog", Reason: "multi-workspace filtered backlog — same semantics as GET /api/items"},
	{Method: "GET", Path: "/api/items/changes", Reason: "multi-workspace delta polling — returns filtered changed IDs/watermark, not per-item 404"},
	{Method: "POST", Path: "/api/items/batch", Reason: "multi-workspace filtered bulk fetch — 200 with inaccessible ids omitted, not per-item 404"},

	// Authenticated-only endpoint (no workspace permission gate). Returns
	// global cache statistics; behavior is auth-or-401 with no per-actor
	// distinction beyond that. Not a fit for any workspace-scoped class.
	{Method: "GET", Path: "/api/items/cache-stats", Reason: "auth-only, no workspace permission gate"},

	// New-resource creation. Idempotency of repeated calls across actors
	// requires per-actor fixture refresh (each successful create pollutes
	// state); design decision still pending. Coverage exists via existing
	// integration tests for the canEdit path.
	{Method: "POST", Path: "/api/items", Reason: "create endpoint — needs workspace.item.create class + per-actor fixture refresh"},
	{Method: "POST", Path: "/api/items/{id}/move-workspace/preview", Reason: "cross-workspace operation requires source item.edit plus destination item.create; covered by focused dual-workspace authorization tests"},
	{Method: "POST", Path: "/api/items/{id}/move-workspace", Reason: "cross-workspace mutation requires source item.edit plus destination item.create and consumes the source fixture; covered by focused dual-workspace authorization tests"},

	// Destructive ops. Adding a representative for workspace.item.delete
	// would have the first successful actor consume the fixture, breaking
	// subsequent actor iterations. Stays exempted until per-actor fixture
	// refresh lands; meanwhile classification intent is documented here.
	{Method: "DELETE", Path: "/api/items/{id}", Reason: "destructive (workspace.item.delete intent) — needs per-actor fixture refresh"},
	{Method: "DELETE", Path: "/api/items/{id}/cascade", Reason: "destructive (workspace.item.delete intent) — needs per-actor fixture refresh"},
	{Method: "DELETE", Path: "/api/items/{id}/watch", Reason: "destructive (workspace.item.view intent — toggles state) — needs per-actor fixture refresh"},
	{Method: "DELETE", Path: "/api/items/{id}/unschedule", Reason: "destructive (workspace.item.edit intent — consumes schedule fixture)"},
	{Method: "DELETE", Path: "/api/items/{id}/recurrence", Reason: "destructive (workspace.item.edit intent — consumes recurrence fixture)"},
	{Method: "DELETE", Path: "/api/items/{id}/labels/{labelId}", Reason: "destructive (workspace.item.edit intent — needs label fixture)"},

	// Endpoints with non-workspace-scoped gates. These don't fit the
	// 8-actor workspace matrix model; coverage belongs in their own
	// focused tests.
	{Method: "DELETE", Path: "/api/items/{id}/related-work-item", Reason: "owner/personal-workspace gate (not workspace-role gated) — different policy model"},
	{Method: "GET", Path: "/api/items/{id}/attachments", Reason: "gates on CanModifyItemAttachment via service — covered by attachments-idor.spec.ts"},
	{Method: "GET", Path: "/api/items/{id}/events", Reason: "SSE stream (PermissionItemView-gated) — the matrix driver would hang on the long-lived response; covered by item-detail-sse-live.spec.ts"},
	{Method: "POST", Path: "/api/items/{itemId}/agent-runs", Reason: "agent-run rerun (PermissionItemEdit-gated) — spawns a coding-agent run; per-actor fixture refresh + runner stubbing needed before matrixing"},

	// /api/comments — comment edit/delete have owner-or-comment.edit_others
	// gate (not a simple workspace permission). Needs a dedicated
	// `workspace.comment.edit` class with 2 separate fixtures (own-comment
	// + other-user comment). Deferred to a focused slice.
	{Method: "PUT", Path: "/api/comments/{id}", Reason: "owner-or-comment.edit_others gate — needs dedicated workspace.comment.edit class with 2-fixture setup"},
	{Method: "DELETE", Path: "/api/comments/{id}", Reason: "owner-or-comment.edit_others gate — destructive + needs 2-fixture setup"},

	// /api/attachments — DELETE consumes the fixture; needs per-actor
	// refresh before being exercised. Classification intent is workspace.item.edit.
	{Method: "DELETE", Path: "/api/attachments/{attachmentId}", Reason: "destructive (workspace.item.edit intent) — needs per-actor fixture refresh"},

	// Incident responder actions gate on team membership ("responder-ship"),
	// not item workspace permission: the 3am responder may have no rights in
	// the item's workspace. Exact allow/deny contracts are covered by
	// TestItemIncidentLifecycleAuthorization.
	{Method: "POST", Path: "/api/items/{id}/incident/acknowledge", Reason: "responder-ship gate (team membership/admin or teams.manage), independent of item workspace permission — covered by TestItemIncidentLifecycleAuthorization"},
	{Method: "POST", Path: "/api/items/{id}/incident/unacknowledge", Reason: "responder-ship gate (team membership/admin or teams.manage), independent of item workspace permission — covered by TestItemIncidentLifecycleAuthorization"},
	{Method: "POST", Path: "/api/items/{id}/incident/resolve", Reason: "responder-ship gate (team membership/admin or teams.manage), independent of item workspace permission — covered by TestItemIncidentLifecycleAuthorization"},

	// /api/links — DELETE consumes the link fixture; same as attachments.
	{Method: "DELETE", Path: "/api/links/{linkId}", Reason: "destructive (workspace.item.edit intent) — needs per-actor fixture refresh"},

	// Multi-workspace filtered list endpoint — same semantics as the
	// other filtered-list exemptions above.
	{Method: "GET", Path: "/api/links/search", Reason: "multi-workspace filtered search for linkable items — 200 with filtered results, not 404"},
	{Method: "GET", Path: "/api/links/batch", Reason: "multi-workspace filtered batch links fetch — 200 with per-item filtered results (empty for inaccessible items), not 404"},
}
