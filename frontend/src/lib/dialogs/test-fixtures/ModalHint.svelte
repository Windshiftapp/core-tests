<script>
  import Modal from '../Modal.svelte';
  let editor = $state('');
</script>

<Modal isOpen ariaLabel="Hint dialog">
  {#snippet children(hint)}
    <output data-testid="submit-hint">{hint}</output>
    <button data-testid="add-textarea" onclick={() => editor = 'textarea'}>Add textarea</button>
    <button data-testid="add-editor" onclick={() => editor = 'editor'}>Add editor</button>
    <button data-testid="remove-editor" onclick={() => editor = ''}>Remove editor</button>
    {#if editor === 'textarea'}<textarea aria-label="Description"></textarea>{/if}
    {#if editor === 'editor'}<div contenteditable="true" tabindex="0" role="textbox" aria-label="Description"></div>{/if}
  {/snippet}
</Modal>
