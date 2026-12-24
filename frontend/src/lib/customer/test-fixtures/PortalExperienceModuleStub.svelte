<script>
  let { experience = null } = $props();
</script>

<div data-testid="portal-experience-module">{experience?.slug || 'verification'}</div>
