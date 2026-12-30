import { shallowRef } from 'vue'

export interface ConfirmOptions {
  title: string
  description?: string
  confirmText?: string
  destructive?: boolean
}

/** The open question; rendered once by `ConfirmHost` in App.vue. */
export const confirmRequest = shallowRef<(ConfirmOptions & { resolve: (ok: boolean) => void }) | null>(null)

/** Replaces `window.confirm`: resolves true only when the user confirms. */
export function askConfirm(options: ConfirmOptions): Promise<boolean> {
  // A newer question supersedes one that is still open.
  confirmRequest.value?.resolve(false)
  return new Promise((resolve) => {
    confirmRequest.value = { ...options, resolve }
  })
}

export function answerConfirm(ok: boolean) {
  const request = confirmRequest.value
  confirmRequest.value = null
  request?.resolve(ok)
}
