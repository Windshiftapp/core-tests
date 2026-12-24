<script>
  import FormField from './FormField.svelte';
  import Label from './Label.svelte';
  import Input from './Input.svelte';
  import BasePicker from '../pickers/BasePicker.svelte';
  let { error = '' } = $props();
</script>
<FormField class="contents" helper="Choose an owner" {error} requiredMark>
  <Label required dataTestid="owner-label">Owner</Label>
  <BasePicker triggerTestid="owner" items={[{id: 1, name: 'Ada'}]}>
    <span>Choose an owner</span>
  </BasePicker>
</FormField>
<FormField label="Due" helper="Date and time">
  <Input type="datetime-local" dataTestid="due" />
</FormField>
