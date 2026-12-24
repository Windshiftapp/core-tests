<script>
  import { onMount } from 'svelte';
  let { workspaceId } = $props();
  let loadedWorkspace = $state(null);
  onMount(() => { loadedWorkspace = workspaceId; });
</script>
<div data-testid="mounted-workspace">{loadedWorkspace}</div>
