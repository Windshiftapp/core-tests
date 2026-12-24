<script>
  import Button from '@core/lib/components/Button.svelte';
  import Input from '@core/lib/components/Input.svelte';
  import Select from '@core/lib/components/Select.svelte';
  import TextField from '@core/lib/components/TextField.svelte';
  import TextareaField from '@core/lib/components/TextareaField.svelte';
  import SelectField from '@core/lib/components/SelectField.svelte';
  import StatusButton from '@core/lib/components/StatusButton.svelte';
  import Spinner from '@core/lib/components/Spinner.svelte';
  import Chip from '@core/lib/components/Chip.svelte';
  import Tabs from '@core/lib/components/Tabs.svelte';
  import TabStrip from '@core/lib/components/TabStrip.svelte';
  import Text from '@core/lib/components/Text.svelte';
  import Pagination from '@core/lib/components/Pagination.svelte';
  import Modal from '@core/lib/dialogs/Modal.svelte';
  import ModalHeader from '@core/lib/dialogs/ModalHeader.svelte';
  import StatusModal from '@core/lib/dialogs/StatusModal.svelte';
  import { i18n } from '@core/lib/stores/i18n.svelte.js';
  import { brandStyle } from '@core/lib/utils/brandStyle.js';
  i18n.init();
  let chips = $state(['Alpha', 'Beta']);
  let activeTab = $state('alpha');
  let currentPage = $state(2);
  let modalOpen = $state(false);
  let statusOpen = $state(false);
  let fieldError = $state('');
  let fieldInput = $state(null);
  const tabs = [{id: 'alpha', label: 'Alpha with a long translated label', testid: 'tab-alpha'}, {id: 'beta', label: 'Beta with a long translated label', testid: 'tab-beta'}];
</script>

<main style="padding: 2rem; background: var(--ds-surface-raised);">
  <button data-testid="start">Start</button>
  <Button variant="link" dataTestid="link-action">Link action</Button>
  <Button variant="primary" dataTestid="primary">Primary action</Button>
  <Button variant="danger" dataTestid="danger">Danger action</Button>
  <Button variant="selected" dataTestid="selected">Selected action</Button>
  <Button title="Delete Alpha" dataTestid="delete-alpha"><svg aria-hidden="true" width="16" height="16"></svg></Button>
  <Button title="Delete Beta" dataTestid="delete-beta"><svg aria-hidden="true" width="16" height="16"></svg></Button>
  <Button size="small" class="px-2" dataTestid="compact">Compact</Button>
  <Button class="px-2 sm:px-4 hover:px-6" dataTestid="scoped-padding">Scoped</Button>
  <Button class="px-2! px-4" dataTestid="important-padding">Important</Button>
  <div class="ds-brand-scope" style={brandStyle('#facc15')}><Button variant="primary" dataTestid="branded">Branded</Button></div>
  {#each ['small', 'medium', 'large'] as size}
    <div style="display:flex; align-items:start; gap:1rem; margin-top:1rem;">
      <Button {size} dataTestid={`button-${size}`}>Action</Button>
      <Input {size} dataTestid={`input-${size}`} />
      <Select {size} dataTestid={`select-${size}`} id={`select-${size}`} options={[{value: 'x', label: 'Example'}]} value="x" />
    </div>
  {/each}
  <p data-testid="metadata" style="color:var(--ds-text-subtlest);">Meaningful timestamp</p>
  <div data-testid="body-text"><Text>Default body text</Text></div>
  <div data-testid="heading-text"><Text size="heading">Heading text</Text></div>
  <div data-testid="explicit-weight"><Text size="heading" weight="normal">Normal heading</Text></div>
  <div data-testid="sunken" style="background:var(--ds-surface-sunken);">Sunken surface</div>
  <div data-testid="status-group">
    {#each ['passed', 'failed', 'blocked', 'skipped'] as status}
      <StatusButton {status} selected dataTestid={`result-${status}`} class="px-3 py-2">{status}</StatusButton>
    {/each}
  </div>
  <div data-testid="loading"><Spinner /> Loading…</div>
  <div data-testid="chip-list">
    {#each chips as chip (chip)}
      <Chip removable removeLabel={`Remove ${chip}`} removeTestid={`remove-${chip}`} onRemove={() => chips = chips.filter(value => value !== chip)}>{chip}</Chip>
    {/each}
    <button data-testid="after-chips">After chips</button>
  </div>
  <TextField label="Name" dataTestid="name" helper="Your display name" error={fieldError} bind:inputRef={fieldInput} />
  <Button dataTestid="validate" onclick={() => { fieldError = 'Name is required'; fieldInput.focus(); }}>Validate</Button>
  <Button dataTestid="clear-error" onclick={() => fieldError = ''}>Clear error</Button>
  <TextareaField label="Description" dataTestid="description" />
  <SelectField label="State" dataTestid="state" options={[{value:'open',label:'Open'}]} />
  <Tabs {tabs} bind:activeTab><p data-testid="tab-content">{activeTab}</p></Tabs>
  <div style="margin-top:2rem;"><TabStrip tabs={tabs.map(tab => ({...tab, testid: `strip-${tab.id}`}))} bind:activeTab><p data-testid="strip-content">{activeTab}</p></TabStrip></div>
  <Pagination {currentPage} totalItems={60} itemsPerPage={10} showPageSizes={false} onpageChange={event => currentPage = event.detail.page} />
  <p data-testid="page-number">{currentPage}</p>
  <Button dataTestid="open-modal" onclick={() => modalOpen = true}>Open modal</Button>
  <Modal isOpen={modalOpen} dataTestid="named-modal" onclose={() => modalOpen = false}><ModalHeader title="Named modal" onClose={() => modalOpen = false} /></Modal>
  <Button dataTestid="open-status" onclick={() => statusOpen = true}>Open status</Button>
  <StatusModal isOpen={statusOpen} categories={[{id:1,name:'Open'}]} oncancel={() => statusOpen = false} />
</main>
