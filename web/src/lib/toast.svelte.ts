export type ToastKind = 'info' | 'success' | 'error'
export type Toast = { id: number; kind: ToastKind; message: string }

/** Small global toast queue; the shell renders it and announces politely. */
class Toaster {
  items = $state<Toast[]>([])
  private next = 1

  push(message: string, kind: ToastKind = 'info', ttlMs = 4000): number {
    const id = this.next++
    this.items = [...this.items, { id, kind, message }]
    if (ttlMs > 0 && typeof window !== 'undefined') {
      setTimeout(() => this.dismiss(id), ttlMs)
    }
    return id
  }

  success(message: string): number {
    return this.push(message, 'success')
  }

  error(message: string): number {
    return this.push(message, 'error', 6000)
  }

  dismiss(id: number): void {
    this.items = this.items.filter((t) => t.id !== id)
  }
}

export const toast = new Toaster()
