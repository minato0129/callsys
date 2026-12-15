import { useEffect, useState } from 'react'
import { isStandalone } from './push'

// 学生はスマホ・タブレットのブラウザでは呼び出せず、アプリ(ホーム画面に追加した PWA)で使う。
// アプリにしておけば、QR コードを読み取らなくても、授業中はアプリを開くだけでその授業の画面が開くため。
// PC は実習室などで使うので対象外(ブラウザのままで使える)

export type BIPEvent = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }> }

// Chrome(Android)の「インストール」の合図は、ページを開いてすぐに 1 回だけ来る。
// 画面ができる前に来ることもあるので、読み込んだ時点から受け取っておく
let deferred: BIPEvent | null = null
let installed = false
const listeners = new Set<() => void>()
const notify = () => listeners.forEach((f) => f())
if (typeof window !== 'undefined') {
  window.addEventListener('beforeinstallprompt', (e) => { e.preventDefault(); deferred = e as BIPEvent; notify() })
  window.addEventListener('appinstalled', () => { deferred = null; installed = true; notify() })
}

export function useInstallPrompt() {
  const [, tick] = useState(0)
  useEffect(() => {
    const f = () => tick((n) => n + 1)
    listeners.add(f)
    return () => { listeners.delete(f) }
  }, [])
  const install = async () => {
    if (!deferred) return false
    const e = deferred
    await e.prompt()
    const { outcome } = await e.userChoice
    if (outcome === 'accepted') { deferred = null; installed = true; notify() }
    return outcome === 'accepted'
  }
  return { canInstall: !!deferred, installed, install }
}

const ua = () => navigator.userAgent

// スマホ・タブレットか(iPad は PC 用の表示で Mac と名乗るので、タッチの有無で見分ける)
export function isMobileDevice() {
  return /Android|iPhone|iPad|iPod/i.test(ua()) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
}

export type BrowserKind = 'ios-safari' | 'ios-other' | 'android' | 'inapp'

// どの手順を案内するか
export function browserKind(): BrowserKind {
  const u = ua()
  // LINE・Teams・Instagram などのアプリの中のブラウザでは、ホーム画面に追加できない
  if (/Line\/|FBAN|FBAV|Instagram|MicroMessenger|KAKAOTALK|Teams\/|TeamsMobile|Twitter/i.test(u)) return 'inapp'
  const ios = /iPhone|iPad|iPod/.test(u) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  if (ios) return /CriOS|FxiOS|EdgiOS|OPiOS|GSA\//.test(u) ? 'ios-other' : 'ios-safari'
  return 'android'
}

// 学生がアプリにしないと使えない状態か
export function needsApp(role: string | undefined) {
  if (role !== 'STUDENT' || !isMobileDevice() || isStandalone()) return false
  // 開発中だけ、スマホのブラウザで画面を確かめられるようにする(?browser=1)
  if (import.meta.env.DEV && new URLSearchParams(location.search).has('browser')) return false
  return true
}
