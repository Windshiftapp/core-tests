<script>
  import ItemDetailMainFields from './ItemDetailMainFields.svelte';
  import ItemDetailSidebar from './ItemDetailSidebar.svelte';

  // Mirrors ItemDetailContent: both regions read the shared item-detail store
  // for custom-field edit state, so an outside click can distinguish owners.
  let { item, workspace, workspaceScreenFields, customFieldDefinitions, onsaveField = null } = $props();
</script>

<div>
  <ItemDetailMainFields
    {item}
    canEdit={true}
    {workspaceScreenFields}
    {customFieldDefinitions}
    editableScreenFieldIds={null}
    saving={false}
    {onsaveField}
  />
  <ItemDetailSidebar
    {item}
    {workspace}
    {workspaceScreenFields}
    {customFieldDefinitions}
    statusOptions={[]}
    milestones={[]}
    iterations={[]}
    priorities={[]}
    timeProjects={[]}
    moduleSettings={{}}
    dropdownItems={[]}
    onsaveField={onsaveField}
  />
</div>
