export class Clipboard {
  // 以 HTTP 访问面板时浏览器不提供 navigator.clipboard，退回到选中文本后执行 copy 命令
  static async copy(text: string): Promise<void> {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(text)
      return
    }
    const active = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const textarea = document.createElement('textarea')
    textarea.value = text
    textarea.readOnly = true
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    // 放在当前焦点旁边：对话框会把移到外面的焦点拉回去，导致选区丢失
    ;(active?.parentElement ?? document.body).append(textarea)
    textarea.select()
    try {
      if (!document.execCommand('copy')) {
        throw new Error('copy command failed')
      }
    } finally {
      textarea.remove()
      active?.focus()
    }
  }
}
