<script>
  import FormField from './FormField.svelte';
  import Input from './Input.svelte';
  import BasePicker from '../pickers/BasePicker.svelte';
  let { error = '', helper = 'Choose your region', picker = false } = $props();
</script>

<p id="existing-description">Existing description</p>
<FormField label="Region" {helper} {error} required>
  {#if picker}
    <BasePicker items={[{ id: 'eu', name: 'Europe' }]} ariaDescribedby="existing-description" inputTestid="field-control" />
  {:else}
    <Input ariaDescribedby="existing-description" dataTestid="field-control" />
  {/if}
</FormField>
