<script>
  import { useMainAppWorkspaceContext } from '../useMainAppWorkspaceContext.svelte.js';
  let { route, personalWorkspaceId = null } = $props();
  import MountOnlyWorkspaceTool from './MountOnlyWorkspaceTool.svelte';
  const lifetime = useMainAppWorkspaceContext(() => route, () => personalWorkspaceId);
</script>

<div data-testid="route-context-path">{route.path}</div>
{#if lifetime.ready}
  {#key lifetime.generation}
    <MountOnlyWorkspaceTool workspaceId={route.params?.id ?? personalWorkspaceId} />
  {/key}
{/if}
