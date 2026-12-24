<script>
  let { formId = null, initialDetail = null } = $props();
</script>

<div
  data-testid="public-form-renderer"
  data-form-id={formId ?? ''}
  data-detail-form-id={initialDetail?.form_id ?? ''}
></div>
