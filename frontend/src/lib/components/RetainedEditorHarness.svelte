<script>
  import VirtualRows from './VirtualRows.svelte';
  import EditableField from '../editors/EditableField.svelte';
  let { items, oncommit } = $props();
  let list = $state(null);
</script>

<div bind:this={list}>
  <VirtualRows {items} getKey={(item) => item.key} listElement={list} identity="retained-editor">
    {#snippet row(item, virtual)}
      <div use:virtual.attach data-testid={`row-${item.key}`}>
        <EditableField value={item.label} {oncommit} displayTestid={`edit-${item.key}`}>
          {#snippet display()}{item.label}{/snippet}
          {#snippet editor({ draft, setDraft, error })}
            <input data-testid={`draft-${item.key}`} value={draft} oninput={(event) => setDraft(event.currentTarget.value)} />
            {#if error}<span data-testid={`error-${item.key}`}>{error}</span>{/if}
          {/snippet}
        </EditableField>
      </div>
    {/snippet}
  </VirtualRows>
</div>
