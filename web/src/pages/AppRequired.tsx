import { useEffect, useState } from 'react'
import { api, slotLabel, type Room } from '../api'
import { useApp } from '../app-context'
import { LogoutButton } from '../components'
import { copyText } from '../clipboard'
import { browserKind, useInstallPrompt } from '../install'

// 学生がスマホのブラウザで開いたとき、呼び出しの画面の代わりに出す。アプリ(ホーム画面に追加)にしないと使えない
export default function AppRequired() {
  const { user } = useApp()
  const { canInstall, installed, install } = useInstallPrompt()
  const [rooms, setRooms] = useState<Room[] | null>(null)
  const [copied, setCopied] = useState(false)
  const kind = browserKind()
  const url = `${location.origin}/`

  // QR から参加した直後なら、参加は済んでいることを伝える(アプリを開けばすぐ使える)
  useEffect(() => { api.myRooms().then((d) => setRooms(d.rooms)).catch(() => setRooms([])) }, [])

  const copy = async () => {
    if (await copyText(url)) { setCopied(true); window.setTimeout(() => setCopied(false), 2000) }
  }

  return (
    <main className="page stack app-required">
      <div className="app-required-head">
        <img src="/icon-192.png" alt="" width={72} height={72} />
        <h1>アプリにして使ってください</h1>
        <p>先生呼び出しは、<b>ホーム画面に追加したアプリ</b>で使います。アプリにすると、QR コードを読み取らなくても、授業中はアプリを開くだけで先生を呼び出せます。自分の番の通知も届きます。</p>
      </div>

      {rooms && rooms.length > 0 && (
        <div className="callout">
          <p className="callout-title">授業への参加は済んでいます</p>
          <p>{rooms.map((r) => `${r.subject}(${slotLabel(r)})`).join('、')}。アプリを開いてログインすると、授業の画面が出ます。</p>
        </div>
      )}

      <section className="app-steps">
        {kind === 'inapp' ? (
          <>
            <h2>このままでは追加できません</h2>
            <p>LINE や Teams などのアプリの中で開いています。右上(または右下)のメニューから「<b>ブラウザで開く</b>」を選ぶか、リンクをコピーして <b>{/iPhone|iPad|iPod|Mac/.test(navigator.userAgent) ? 'Safari' : 'Chrome'}</b> で開いてください。</p>
            <button type="button" className="btn wide" onClick={() => void copy()}>{copied ? 'コピーしました' : 'リンクをコピー'}</button>
          </>
        ) : kind === 'ios-other' ? (
          <>
            <h2>Safari で開いてください</h2>
            <p>iPhone・iPad では、<b>Safari</b> から追加します。リンクをコピーして Safari で開き、表示される手順で追加してください。</p>
            <button type="button" className="btn wide" onClick={() => void copy()}>{copied ? 'コピーしました' : 'リンクをコピー'}</button>
          </>
        ) : kind === 'ios-safari' ? (
          <>
            <h2>ホーム画面に追加する(iPhone・iPad)</h2>
            <ol className="app-step-list">
              <li>画面の下(iPad は上)の<b>共有ボタン</b> <ShareIcon /> を押す</li>
              <li>「<b>ホーム画面に追加</b>」を選ぶ(見つからないときは下にスクロール)</li>
              <li>右上の「<b>追加</b>」を押す</li>
              <li>ホーム画面にできた「<b>先生呼び出し</b>」を開き、もう一度 Microsoft でログインする</li>
            </ol>
          </>
        ) : installed ? (
          <>
            <h2>インストールしました</h2>
            <p>ホーム画面(またはアプリの一覧)にできた「<b>先生呼び出し</b>」を開いてください。</p>
          </>
        ) : (
          <>
            <h2>アプリをインストールする(Android)</h2>
            {canInstall ? (
              <button type="button" className="btn primary wide large" onClick={() => void install()}>アプリをインストール</button>
            ) : (
              <ol className="app-step-list">
                <li>Chrome の右上のメニュー(︙)を押す</li>
                <li>「<b>アプリをインストール</b>」(または「ホーム画面に追加」)を選ぶ</li>
                <li>ホーム画面にできた「<b>先生呼び出し</b>」を開く</li>
              </ol>
            )}
          </>
        )}
      </section>

      <p className="hint">すでにアプリにしている人は、ホーム画面の「先生呼び出し」から開いてください(標準のカメラで QR を読み取ると、アプリではなくブラウザで開きます)。</p>
      {user && <p className="hint">{user.name} でログイン中</p>}
      <LogoutButton />
    </main>
  )
}

// iOS の共有ボタン(四角から上向きの矢印)
function ShareIcon() {
  return (
    <svg className="share-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-label="共有ボタン">
      <path d="M12 3v12M8 7l4-4 4 4M5 11v8a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-8" />
    </svg>
  )
}
