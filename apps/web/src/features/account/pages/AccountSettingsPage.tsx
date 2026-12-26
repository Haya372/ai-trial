import { Alert, AlertDescription, Button, Loading, Text } from '@repo/ui'
import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { AccountResponse } from '../../../api/generated'
import EmailSection from '../components/EmailSection'
import IdentitySection from '../components/IdentitySection'
import OperationDialogs from '../components/OperationDialogs'
import PasswordChangeDialog from '../components/PasswordChangeDialog'
import PasswordRequiredDialog from '../components/PasswordRequiredDialog'
import PasswordSection from '../components/PasswordSection'
import ReauthDialog from '../components/ReauthDialog'
import RecoveryCodesReissueDialog from '../components/RecoveryCodesReissueDialog'
import TwoFactorDisableDialog from '../components/TwoFactorDisableDialog'
import TwoFactorSection from '../components/TwoFactorSection'
import WithdrawalSection from '../components/WithdrawalSection'
import {
  AccountUnauthorizedError,
  useAccountQuery,
} from '../hooks/useAccountQuery'
import { useReauthGate } from '../hooks/useReauthGate'
import type { ReauthCallbackError, ReauthOperation } from '../reauth'

interface AccountSettingsPageProps {
  onUnauthorized: () => void
  /** Error of a reauthentication with the IdP, passed from /sso/callback. */
  initialReauthError?: ReauthCallbackError
  /** Operation to resume after a successful reauthentication with the IdP. */
  initialOperation?: ReauthOperation
}

export default function AccountSettingsPage({
  onUnauthorized,
  initialReauthError,
  initialOperation,
}: AccountSettingsPageProps) {
  const { t } = useTranslation('account')
  const { data, error, isPending, refetch } = useAccountQuery()
  const isUnauthorized = error instanceof AccountUnauthorizedError

  useEffect(() => {
    if (isUnauthorized) {
      onUnauthorized()
    }
  }, [isUnauthorized, onUnauthorized])

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6 p-4">
      <Link
        to="/"
        className="text-sm text-primary underline-offset-4 hover:underline"
      >
        {t('page.backToCalendar')}
      </Link>
      <Text variant="h1">{t('page.title')}</Text>
      {initialReauthError && (
        <Alert variant="destructive">
          <AlertDescription>
            {t(`reauth.callbackErrors.${initialReauthError}`)}
          </AlertDescription>
        </Alert>
      )}
      {data ? (
        <AccountSections
          account={data}
          initialOperation={initialOperation}
          onAccountStale={() => void refetch()}
          onUnauthorized={onUnauthorized}
        />
      ) : isPending ? (
        <Loading label={t('page.loading')} />
      ) : isUnauthorized ? null : (
        <div className="flex flex-col items-start gap-2">
          <Alert variant="destructive">
            <AlertDescription>{t('page.fetchError')}</AlertDescription>
          </Alert>
          <Button variant="outline" onClick={() => void refetch()}>
            {t('page.reload')}
          </Button>
        </div>
      )}
    </div>
  )
}

interface AccountSectionsProps {
  account: AccountResponse
  initialOperation: ReauthOperation | undefined
  onAccountStale: () => void
  onUnauthorized: () => void
}

function AccountSections({
  account,
  initialOperation,
  onAccountStale,
  onUnauthorized,
}: AccountSectionsProps) {
  // The server already reauthenticated the session when /sso/callback passes
  // an operation, so its dialog opens without asking again.
  const [activeOperation, setActiveOperation] =
    useState<ReauthOperation | null>(initialOperation ?? null)
  // Not a ReauthOperation: the current password entered in the dialog is the
  // reauthentication (SPEC-014).
  const [passwordChangeOpen, setPasswordChangeOpen] = useState(false)
  const [passwordRequiredOpen, setPasswordRequiredOpen] = useState(false)
  // Not ReauthOperations either: both dialogs ask for the password themselves
  // (SPEC-016).
  const [twoFactorDialog, setTwoFactorDialog] = useState<
    'disable' | 'reissue' | null
  >(null)
  const [unlinkProvider, setUnlinkProvider] = useState<string | null>(
    // When /sso/callback passes unlinkIdentity, infer the provider from the
    // account since the page doesn't carry it through the SSO redirect.
    initialOperation === 'unlinkIdentity'
      ? (account.identities[0]?.provider ?? null)
      : null,
  )
  const gate = useReauthGate({
    reauthenticatedUntil: account.reauthenticatedUntil,
    onProceed: setActiveOperation,
  })

  const handleReauthenticated = () => {
    // Fetch the new reauthenticatedUntil so that operations within the next
    // 10 minutes skip the dialog.
    onAccountStale()
    gate.dialog.onReauthenticated()
  }

  const handleReauthRequired = (operation: ReauthOperation) => {
    setActiveOperation(null)
    // The cached reauthenticatedUntil still looks valid; refetch it so that the
    // next click asks for reauthentication again.
    onAccountStale()
    gate.handleReauthRequired(operation)
  }

  const handleUnlink = (provider: string) => {
    if (!account.hasPassword) {
      // Without a password, unlinking would leave the user unable to log in.
      setPasswordRequiredOpen(true)
      return
    }
    setUnlinkProvider(provider)
    gate.request('unlinkIdentity')
  }

  return (
    <>
      <EmailSection
        email={account.email}
        onChange={() => gate.request('emailChange')}
      />
      <PasswordSection
        hasPassword={account.hasPassword}
        onChange={() => setPasswordChangeOpen(true)}
        onSetup={() => gate.request('passwordSetup')}
      />
      <TwoFactorSection
        hasPassword={account.hasPassword}
        twoFactor={account.twoFactor}
        onEnable={() => gate.request('twoFactorEnable')}
        onReissue={() => setTwoFactorDialog('reissue')}
        onDisable={() => setTwoFactorDialog('disable')}
      />
      <IdentitySection
        identities={account.identities}
        onUnlink={handleUnlink}
      />
      <WithdrawalSection onWithdraw={() => gate.request('withdrawal')} />
      <ReauthDialog
        operation={gate.dialog.operation}
        hasPassword={account.hasPassword}
        expired={gate.dialog.expired}
        onCancel={gate.dialog.onCancel}
        onReauthenticated={handleReauthenticated}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
      <OperationDialogs
        operation={activeOperation}
        unlinkProvider={unlinkProvider}
        onClose={() => setActiveOperation(null)}
        onReauthRequired={handleReauthRequired}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
        onWithdrawn={onUnauthorized}
      />
      <PasswordChangeDialog
        open={passwordChangeOpen}
        onClose={() => setPasswordChangeOpen(false)}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
      <TwoFactorDisableDialog
        open={twoFactorDialog === 'disable'}
        sessionIssuedVia={account.sessionIssuedVia}
        onClose={() => setTwoFactorDialog(null)}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
      <RecoveryCodesReissueDialog
        open={twoFactorDialog === 'reissue'}
        onClose={() => setTwoFactorDialog(null)}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
      <PasswordRequiredDialog
        open={passwordRequiredOpen}
        onClose={() => setPasswordRequiredOpen(false)}
        onSetupPassword={() => {
          setPasswordRequiredOpen(false)
          gate.request('passwordSetup')
        }}
      />
    </>
  )
}
