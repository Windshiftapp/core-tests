<script>
  import VirtualRows from './VirtualRows.svelte';
  let { items, enabled = true, table = false, identity = 'fixture', onrangechange = null, showRows = true } = $props();
  let list = $state(null);
</script>

{#if table}
  <table>
    <tbody bind:this={list}>
      <VirtualRows {items} getKey={(item) => item.key} {enabled} {identity} listElement={list} {onrangechange}>
        {#snippet row(item, virtual)}
          <tr use:virtual.attach data-testid={`row-${item.key}`}><td><button data-testid={`focus-${item.key}`}>{item.label}</button></td></tr>
        {/snippet}
        {#snippet spacer(size)}<tr aria-hidden="true"><td colspan="1" style={`height:${size}px;padding:0;border:0`}></td></tr>{/snippet}
      </VirtualRows>
    </tbody>
  </table>
{:else}
  <div bind:this={list}>
    <VirtualRows {items} getKey={(item) => item.key} {enabled} {identity} listElement={list} {onrangechange}>
      {#snippet row(item, virtual)}
        {#if showRows}
        <div use:virtual.attach data-testid={`row-${item.key}`}>
          <button data-testid={`focus-${item.key}`}>{item.label}</button>
        </div>
        {/if}
      {/snippet}
    </VirtualRows>
  </div>
{/if}
