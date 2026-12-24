<script>
  import Modal from '../Modal.svelte';
  import ModalHeader from '../ModalHeader.svelte';
  const instanceId = $props.id();
  let { title = 'Edit customer', explicitLabel = undefined, explicitId = undefined, explicitHeadingId = undefined, header = true } = $props();
</script>

<Modal isOpen={true} ariaLabel={explicitLabel} ariaLabelledBy={explicitId}>
  {#if header}<ModalHeader {title} showCloseButton={false} />{/if}
  <h2 id={explicitHeadingId || `${instanceId}-explicit`}>Explicit heading</h2>
  <input data-testid="named-input" />
</Modal>
