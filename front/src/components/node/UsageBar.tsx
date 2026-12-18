import { cn } from '@/lib/utils'

// 用量文字下方的进度条；ratio 为 0～1 的使用率，≥0.7 警告色，≥0.9 错误色
export function UsageBar({ text, ratio }: { text: string; ratio: number }) {
  const percent = `${Math.min(Math.max(ratio, 0), 1) * 100}%`
  const color = ratio >= 0.9 ? 'bg-destructive' : ratio >= 0.7 ? 'bg-warning' : 'bg-primary'
  return (
    <div className="min-w-0">
      <div className="whitespace-normal">{text}</div>
      <div className="mt-1.5 h-1 max-w-30 overflow-hidden rounded-full bg-muted" aria-hidden="true">
        <div className={cn('h-full', color)} style={{ inlineSize: percent }} />
      </div>
    </div>
  )
}
