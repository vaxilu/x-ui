import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { NodeApi, type NodeDetail } from '@/api/node'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldGroup, FieldLabel, FieldTitle } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Clipboard } from '@/utils/clipboard'

const INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/vaxilu/x-ui/main/install-server.sh'

// node 不为 null 时显示
export function NodeInstallModal({ node, onClose }: { node: NodeDetail | null; onClose: () => void }) {
  const { t } = useTranslation()

  // 关闭动画期间 node 已为 null，保留最后一次的名称避免标题跳变
  const [prevNode, setPrevNode] = useState(node)
  const [name, setName] = useState(node?.name ?? '')
  const [token, setToken] = useState(node?.token ?? '')
  const [version, setVersion] = useState(node?.install_version ?? '')
  if (node !== prevNode) {
    setPrevNode(node)
    if (node) {
      setName(node.name)
      setToken(node.token)
      setVersion(node.install_version)
    }
  }
  const [resetOpen, setResetOpen] = useState(false)
  const [resetting, setResetting] = useState(false)

  const command = `bash <(curl -Ls ${INSTALL_SCRIPT_URL}) ${location.origin} ${token} ${version}`

  async function copy(text: string) {
    try {
      await Clipboard.copy(text)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('common.copyFailed'))
    }
  }

  async function reset() {
    if (!node) {
      return
    }
    setResetting(true)
    try {
      setToken((await NodeApi.resetToken(node.id)).token)
    } catch (err) {
      const key = NodeApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setResetting(false)
    }
  }

  return (
    <Dialog open={node !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-[640px]">
        <DialogHeader>
          <DialogTitle className="wrap-anywhere">{t('node.install.title', { name })}</DialogTitle>
        </DialogHeader>
        <FieldGroup className="min-w-0">
          <Field>
            <FieldTitle>{t('node.install.command')}</FieldTitle>
            <pre dir="ltr" className="rounded-md bg-muted p-3 font-mono text-[13px] leading-relaxed break-all whitespace-pre-wrap">
              {command}
            </pre>
            <div className="flex justify-end">
              <Button variant="outline" onClick={() => copy(command)}>
                {t('common.copy')}
              </Button>
            </div>
          </Field>
          <Field>
            <FieldLabel htmlFor="node-token">{t('node.install.token')}</FieldLabel>
            <div className="flex gap-2">
              <Input id="node-token" dir="ltr" value={token} readOnly className="min-w-0 flex-1 font-mono" />
              <Button variant="outline" onClick={() => copy(token)}>
                {t('common.copy')}
              </Button>
            </div>
          </Field>
          <div>
            <Button variant="outline" disabled={resetting} onClick={() => setResetOpen(true)}>
              {resetting && <Spinner />}
              {t('node.install.resetToken')}
            </Button>
          </div>
        </FieldGroup>
        <ConfirmDialog
          open={resetOpen}
          onOpenChange={setResetOpen}
          title={t('node.install.resetToken')}
          description={t('node.install.resetConfirm')}
          confirmText={t('node.install.reset')}
          onConfirm={reset}
        />
      </DialogContent>
    </Dialog>
  )
}
