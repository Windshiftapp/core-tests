<script>
  import VirtualRows from './VirtualRows.svelte';
  import { useRoadmapVirtualRows } from '../features/collections/useRoadmapVirtualRows.svelte';
  import { collectionItemRowKey } from '../features/collections/collectionVirtualRows';
  let { items, root } = $props();
  let list = $state(null);
  const model = useRoadmapVirtualRows({
    getItems: () => items, getRoot: () => root, getList: () => list,
    getIdentity: () => 'paired', getEnabled: () => true,
  });
</script>
<div>
  <VirtualRows {items} getKey={collectionItemRowKey} sharedModel={model} pane="left">
    {#snippet row(item, virtual)}<button use:virtual.attach data-testid={`left-${item.id}`}>{item.title}</button>{/snippet}
  </VirtualRows>
</div>
<div bind:this={list}>
  <VirtualRows {items} getKey={collectionItemRowKey} sharedModel={model} pane="right">
    {#snippet row(item, virtual)}<button use:virtual.attach data-testid={`right-${item.id}`}>{item.title}</button>{/snippet}
  </VirtualRows>
</div>
