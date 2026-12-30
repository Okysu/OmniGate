<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import { answerConfirm, confirmRequest } from '@/composables/useConfirm'

/** Renders the question asked with `askConfirm()`. Mounted once, in App.vue. */
const open = computed({
  get: () => confirmRequest.value !== null,
  set: (v) => {
    if (!v)
      answerConfirm(false)
  },
})
// Keeps the text while the dialog fades out.
const shown = shallowRef(confirmRequest.value)
watch(confirmRequest, (r) => {
  if (r)
    shown.value = r
}, { flush: 'sync' })
</script>

<template>
  <ConfirmDialog
    v-model:open="open" :title="shown?.title ?? ''" :description="shown?.description"
    :confirm-text="shown?.confirmText" :destructive="shown?.destructive" @confirm="answerConfirm(true)"
  />
</template>
