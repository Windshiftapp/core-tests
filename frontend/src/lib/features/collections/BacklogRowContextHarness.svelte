<script>
  import BacklogItemRow from './BacklogItemRow.svelte';
  import { provideBacklogSelection } from './backlogSelectionContext.svelte.js';

  // Mirrors CollectionBacklog: the mounted view owns one selection instance
  // and shares it with rows through context.
  let { selection, rowProps = {} } = $props();
  provideBacklogSelection(selection);
</script>

<BacklogItemRow {...rowProps} />
