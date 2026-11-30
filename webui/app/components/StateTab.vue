<template>
  <!-- the machine's effective truth, READ-ONLY: one screen of post-normalize config -
       the serving pick, the provider stack, the model seats, and the two hashes that
       tell written from served. Nothing here edits, saves or mutates. -->
  <div
    ref="rootEl"
    class="state-tab"
    :class="{ narrow }">
    <p
      v-if="state && state.config_path"
      class="state-caption"
      :title="state.config_path">{{ state.config_path }}</p>
    <p
      v-if="loadError"
      class="state-error"
      role="alert">{{ loadError }}</p>

    <template v-if="state">
      <section class="state-block">
        <h3 class="state-heading">serving provider</h3>
        <p
          class="state-serving"
          :class="{ refused: !state.serving_row }">{{ servingText(state) }}</p>
        <p
          v-if="state.serving_row"
          class="state-endpoint">
          {{ state.serving_row.type || "no type" }} - {{ state.serving_row.host || "no host" }}
        </p>
      </section>

      <section class="state-block">
        <h3 class="state-heading">provider stack ({{ state.provider_rows.length }})</h3>
        <p
          v-if="state.provider_rows.length === 0"
          class="state-empty">no provider rows - the stack is empty</p>
        <table
          v-else
          class="state-table">
          <thead>
            <tr>
              <th>name</th>
              <th>type</th>
              <th>host</th>
              <th>key</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in state.provider_rows"
              :key="row.name"
              :class="{ serving: row.serving }">
              <td class="state-name">
                {{ row.name }}
                <span
                  v-if="row.serving"
                  class="state-badge">serving</span>
              </td>
              <td>{{ row.type || "-" }}</td>
              <td class="state-host">{{ row.host || "-" }}</td>
              <td class="state-key">{{ row.api_key_mask || "none" }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="state-block">
        <h3 class="state-heading">model seats</h3>
        <table class="state-table">
          <tbody>
            <tr
              v-for="seat in state.seats"
              :key="seat.seat">
              <td class="state-seat">{{ seat.seat }}</td>
              <td class="state-model">{{ seatText(seat) }}</td>
              <td class="state-knob">{{ seat.key }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="state-block">
        <h3 class="state-heading">hashes</h3>
        <dl class="state-hashes">
          <div class="state-hash-row">
            <dt>effective</dt>
            <dd>
              <code :title="state.effective_hash">{{ shortHash(state.effective_hash) }}</code>
              <span class="state-hash-note">what the machine serves (post-normalize)</span>
            </dd>
          </div>
          <div class="state-hash-row">
            <dt>raw file</dt>
            <dd>
              <code :title="state.raw_hash">{{ shortHash(state.raw_hash) }}</code>
              <span class="state-hash-note">config.yaml as written</span>
            </dd>
          </div>
        </dl>
        <p
          class="state-drift"
          :class="hashesAgree(state) ? 'in-sync' : 'drifted'">
          {{ hashesAgree(state)
            ? "in sync - the file is what the machine serves"
            : "drift - the file differs from what the machine serves (normalization, env, or a hand edit)" }}
        </p>
      </section>

      <p class="state-readonly">read only - this tab never writes config or state</p>
    </template>
    <p
      v-else-if="!loadError"
      class="panel-status">
      loading
    </p>
  </div>
</template>

<script setup lang="ts">
  import { onBeforeUnmount, onMounted, ref } from "vue";
  import { useNarrow } from "../composables/narrow";
  import {
    hashesAgree,
    seatText,
    servingText,
    shortHash,
    startResolvedRefresh,
    type ResolvedState,
  } from "../composables/resolvedState";

  const rootEl = ref<HTMLElement | null>(null);
  const narrow = useNarrow(rootEl);

  const state = ref<ResolvedState | null>(null);
  const loadError = ref("");

  const refresh = startResolvedRefresh({
    onState: (next) => {
      state.value = next;
      loadError.value = "";
    },
    onError: (message) => {
      // a failed read keeps the last paint and says why in one line
      loadError.value = message;
    },
  });

  onMounted(() => refresh.start());
  onBeforeUnmount(() => refresh.stop());
</script>

<style scoped>
  .state-tab {
    display: flex;
    flex-direction: column;
    gap: 14px;
    height: 100%;
    min-width: 0;
    overflow: auto;
    padding: 10px 12px 12px;
  }
  .state-caption {
    margin: 0;
    overflow: hidden;
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 10.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .state-tab.narrow .state-caption {
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .state-error {
    margin: 0;
    color: var(--err);
    font-size: 11px;
    overflow-wrap: anywhere;
  }
  .state-block {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }
  .state-heading {
    margin: 0;
    color: var(--text-dim);
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }
  .state-serving {
    margin: 0;
    color: var(--text);
    font-family: var(--mono);
    font-size: 13px;
  }
  .state-serving.refused {
    color: var(--err);
  }
  .state-endpoint,
  .state-empty,
  .state-hash-note,
  .state-knob {
    margin: 0;
    color: var(--text-dim);
    font-size: 11px;
  }
  .state-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 11.5px;
  }
  .state-table th {
    padding: 2px 8px 2px 0;
    color: var(--text-dim);
    font-weight: 500;
    text-align: left;
  }
  .state-table td {
    padding: 2px 8px 2px 0;
    vertical-align: top;
  }
  .state-table tr.serving .state-name {
    color: var(--accent);
  }
  .state-name,
  .state-seat,
  .state-knob {
    font-family: var(--mono);
    white-space: nowrap;
  }
  .state-model {
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
  .state-host {
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
  .state-key {
    color: var(--text-dim);
    font-family: var(--mono);
    white-space: nowrap;
  }
  .state-badge {
    margin-left: 6px;
    padding: 0 4px;
    border: 1px solid var(--accent);
    border-radius: 3px;
    color: var(--accent);
    font-size: 9.5px;
    text-transform: uppercase;
  }
  .state-hashes {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 0;
  }
  .state-hash-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }
  .state-hash-row dt {
    width: 70px;
    color: var(--text-dim);
    font-size: 11px;
  }
  .state-hash-row dd {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin: 0;
    min-width: 0;
  }
  .state-hash-row code {
    font-family: var(--mono);
    font-size: 12px;
  }
  .state-tab.narrow .state-hash-row dd {
    flex-direction: column;
    gap: 0;
  }
  .state-drift {
    margin: 0;
    font-size: 11px;
  }
  .state-drift.in-sync {
    color: var(--ok);
  }
  .state-drift.drifted {
    color: var(--accent);
  }
  .state-readonly {
    margin: 0;
    color: var(--text-dim);
    font-size: 10.5px;
  }
</style>
