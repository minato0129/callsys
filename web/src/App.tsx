import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { useApp } from './app-context'
import Login from './pages/Login'
import TeacherHome from './pages/TeacherHome'
import TeacherRoom from './pages/TeacherRoom'
import Memos from './pages/Memos'
import StudentHome from './pages/StudentHome'
import StudentRoom from './pages/StudentRoom'
import Scan from './pages/Scan'
import Join from './pages/Join'
import Invite from './pages/Invite'
import Guide from './pages/Guide'
import Account from './pages/Account'
import AppRequired from './pages/AppRequired'
import { needsApp } from './install'
import type { ReactNode } from 'react'

function RequireLogin({ children }: { children: ReactNode }) {
  const { user, loading } = useApp()
  const loc = useLocation()
  if (loading) return <div className="loading" aria-busy>読み込み中…</div>
  if (!user) return <Navigate to={`/login?next=${encodeURIComponent(loc.pathname)}`} replace />
  return <>{children}</>
}

// 学生がスマホ・タブレットのブラウザで開いたときは、アプリにするよう案内して先へ進ませない(PC と先生は対象外)
function StudentApp({ children }: { children: ReactNode }) {
  const { user } = useApp()
  return needsApp(user?.role) ? <AppRequired /> : <>{children}</>
}

function Home() {
  const { user } = useApp()
  return user?.role === 'TEACHER' ? <TeacherHome /> : <StudentApp><StudentHome /></StudentApp>
}

function RoomPage() {
  const { user } = useApp()
  return user?.role === 'TEACHER' ? <TeacherRoom /> : <StudentApp><StudentRoom /></StudentApp>
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route path="/" element={<RequireLogin><Home /></RequireLogin>} />
      <Route path="/rooms/:id" element={<RequireLogin><RoomPage /></RequireLogin>} />
      <Route path="/memos" element={<RequireLogin><Memos /></RequireLogin>} />
      <Route path="/account" element={<RequireLogin><Account /></RequireLogin>} />
      <Route path="/scan" element={<RequireLogin><StudentApp><Scan /></StudentApp></RequireLogin>} />
      <Route path="/join/:roomId" element={<RequireLogin><Join /></RequireLogin>} />
      <Route path="/invite/:token" element={<RequireLogin><Invite /></RequireLogin>} />
      <Route path="/guide" element={<RequireLogin><Guide /></RequireLogin>} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
