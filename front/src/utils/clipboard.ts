export class Clipboard {
  // 以 HTTP 访问面板时浏览器不提供 navigator.clipboard，退回到选中文本后执行 copy 命令
  static async copy(text: string): Promise<void> {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(text)
      return
    }
    // 选中普通文本不需要焦点：对话框会把移到外面的焦点拉回去，用输入框会丢失选区
    const span = document.createElement('span')
    span.textContent = text
    span.style.cssText =
      'position:fixed;top:0;opacity:0;white-space:pre;-webkit-user-select:text;user-select:text'
    document.body.append(span)
    const selection = getSelection()
    selection?.selectAllChildren(span)
    try {
      if (!document.execCommand('copy')) {
        throw new Error('copy command failed')
      }
    } finally {
      selection?.removeAllRanges()
      span.remove()
    }
  }
}
