import { useTranslation } from 'react-i18next'

import { ThemeModeGroup } from '@/components/ThemeSelect'
import { Card, CardContent } from '@/components/ui/card'
import { Field, FieldGroup, FieldTitle } from '@/components/ui/field'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { PALETTES, setPalette, usePalette } from '@/stores/palette'

function PalettePreview() {
  return (
    <span aria-hidden="true" className="flex h-14 overflow-hidden rounded-md border bg-muted dark:bg-background">
      <span className="flex w-1/4 flex-col justify-evenly border-e bg-sidebar px-1.5">
        <span className="size-2 rounded-full bg-primary" />
        <span className="h-1 rounded-full bg-primary/70" />
        <span className="h-1 rounded-full bg-foreground/15" />
        <span className="h-1 w-2/3 rounded-full bg-foreground/15" />
      </span>
      <span className="flex flex-1 flex-col gap-1.5 p-1.5">
        <span className="flex items-center justify-between">
          <span className="h-1 w-1/3 rounded-full bg-foreground/50" />
          <span className="h-2.5 w-1/3 rounded-sm bg-primary" />
        </span>
        <span className="flex flex-1 flex-col justify-evenly rounded-sm border bg-card px-2">
          <span className="h-1 w-4/5 rounded-full bg-primary" />
          <span className="h-1 w-1/2 rounded-full bg-primary/45" />
        </span>
      </span>
    </span>
  )
}

export function ThemeCard() {
  const { t } = useTranslation()
  const palette = usePalette()

  return (
    <Card className="w-full md:max-w-3xl">
      <CardContent className="max-sm:px-4">
        <FieldGroup>
          <Field>
            <FieldTitle>{t('theme.mode')}</FieldTitle>
            <ThemeModeGroup />
          </Field>
          <Field>
            <FieldTitle id="theme-palette">{t('theme.palette')}</FieldTitle>
            <RadioGroup
              value={palette}
              onValueChange={setPalette}
              aria-labelledby="theme-palette"
              className="grid-cols-2 @lg/field-group:grid-cols-4"
            >
              {PALETTES.map((p) => (
                <label
                  key={p}
                  data-palette={p}
                  className="cursor-pointer rounded-xl border bg-card p-2 transition-colors hover:border-primary/60 has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-ring has-aria-checked:border-primary has-aria-checked:ring-1 has-aria-checked:ring-primary"
                >
                  <PalettePreview />
                  <span className="mt-2 flex items-center justify-between gap-1 px-1 text-sm font-medium">
                    {t(`theme.${p}`)}
                    <RadioGroupItem value={p} />
                  </span>
                </label>
              ))}
            </RadioGroup>
          </Field>
        </FieldGroup>
      </CardContent>
    </Card>
  )
}
