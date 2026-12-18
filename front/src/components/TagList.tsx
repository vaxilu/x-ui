import { Badge } from '@/components/ui/badge'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

const MAX_SHOWN = 2

// 最多显示两个标签，其余收进「+n」弹层；moreLabel 是「+n」按钮的无障碍名称；dir 是标签文字的书写方向，域名等用 ltr
export function TagList({ tags, moreLabel, dir }: { tags: string[]; moreLabel: string; dir: 'auto' | 'ltr' }) {
  if (!tags.length) {
    return <span>—</span>
  }
  const hidden = tags.length - MAX_SHOWN
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1">
      {tags.slice(0, MAX_SHOWN).map((tag) => (
        <Badge key={tag} variant="secondary" title={tag} className="max-w-full min-w-0">
          <span dir={dir} className="truncate">
            {tag}
          </span>
        </Badge>
      ))}
      {hidden > 0 && (
        <Popover>
          <PopoverTrigger asChild>
            <button type="button" aria-label={moreLabel} className="cursor-pointer rounded-md">
              <Badge variant="outline" dir="ltr">
                +{hidden}
              </Badge>
            </button>
          </PopoverTrigger>
          <PopoverContent className="flex w-auto max-w-72 flex-wrap gap-1">
            {tags.map((tag) => (
              <Badge key={tag} variant="secondary" className="max-w-full min-w-0">
                <span dir={dir} className="truncate">
                  {tag}
                </span>
              </Badge>
            ))}
          </PopoverContent>
        </Popover>
      )}
    </div>
  )
}
