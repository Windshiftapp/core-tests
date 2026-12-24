<script>
  import ActionCanvasHarness from './ActionCanvasHarness.svelte';
  let { action, flowStore, getEditorData } = $props();
  let nextConfig = $state('{}');
  $effect(() => { flowStore.init(action); });
</script>
<textarea data-testid="metadata-next-config" bind:value={nextConfig}></textarea>
<button data-testid="metadata-apply-config" onclick={() => flowStore.updateNodeConfig('node-2', JSON.parse(nextConfig))}>Apply config</button>
<pre data-testid="metadata-save-payload">{JSON.stringify(flowStore.toApiFormat())}</pre>
{#each flowStore.nodes as node (node.id)}
  <div data-testid={`metadata-${node.id}`}>
    <ActionCanvasHarness data={node.data} editorData={getEditorData()} />
  </div>
{/each}
