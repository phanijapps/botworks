<script lang="ts">
  import DistillationCard from './DistillationCard.svelte';
  import DistillationHealthCard from './DistillationHealthCard.svelte';
  import DreamScheduleCard from './DreamScheduleCard.svelte';
  import DreamProposalsCard from './DreamProposalsCard.svelte';
  import EmbeddingsCard from './EmbeddingsCard.svelte';
  import KnowledgeTypesCard from './KnowledgeTypesCard.svelte';
  import RuntimeInfoCard from './RuntimeInfoCard.svelte';
</script>

<!--
  Advanced settings: a vertical stack of capability cards, grouped by
  domain. New capabilities (embedding model, intent analyzer, multimodal
  analyzer, temperature/reasoning) each add a card — no layout surgery.
  (The analyst's Settings card left with its endpoints, 38a.)
-->
<p class="group-label">Intelligence &amp; memory</p>
<DistillationCard />
<DistillationHealthCard />
<DreamScheduleCard />
<DreamProposalsCard />
<EmbeddingsCard />
<KnowledgeTypesCard />

<p class="group-label">System</p>
<RuntimeInfoCard />
