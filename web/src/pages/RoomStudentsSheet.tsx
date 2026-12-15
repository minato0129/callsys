import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, studentLabel, type Student } from '../api'
import { ErrorText, Sheet } from '../components'

// 授業に参加している学生の一覧。学生を押すと、出席番号・表示名の変更と、授業から外す操作ができる。
// version: 値が変わったら一覧を取り直す(参加・退出のたびに、先生の画面が更新されるため)
export function RoomStudentsSheet({ roomId, version, onClose, onChanged }: {
  roomId: string
  version: unknown
  onClose: () => void
  onChanged: () => void | Promise<void>
}) {
  const [students, setStudents] = useState<Student[] | null>(null)
  const [editing, setEditing] = useState('')
  const [number, setNumber] = useState('')
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    try { setStudents(await api.students(roomId)) } catch (e) { setError((e as Error).message) }
  }, [roomId])
  useEffect(() => { void load() }, [load, version])

  const edit = (s: Student) => {
    setError('')
    setEditing(editing === s.id ? '' : s.id)
    setNumber(s.number ? String(s.number) : '')
    setName(s.name)
  }

  const run = async (action: () => Promise<void>) => {
    setError('')
    setBusy(true)
    try {
      await action()
      setEditing('')
      await load()
      await onChanged()
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }

  // 全角の数字で入力しても使えるようにする
  const typed = number.normalize('NFKC').trim()

  const save = (e: FormEvent, s: Student) => {
    e.preventDefault()
    if (typed !== '' && !/^[1-9]\d{0,3}$/.test(typed)) { setError('番号は 1〜9999 で入力してください'); return }
    void run(() => api.updateStudent(roomId, s.id, typed === '' ? null : Number(typed), name))
  }

  const kick = (s: Student) => {
    if (!confirm(`${studentLabel(s.name, s.number)} さんをこの授業から外しますか?\n呼び出し中なら取り消されます。QR コードを読み直すと、また参加できます。`)) return
    void run(() => api.kickStudent(roomId, s.id))
  }

  const sameNumber = editing !== '' && typed !== '' && students?.some((s) => s.id !== editing && s.number === Number(typed))

  return (
    <Sheet title={students ? `参加している学生(${students.length}人)` : '参加している学生'} onClose={onClose}>
      <div className="stack-tight">
        {students && students.length === 0 && <p className="muted">まだ参加している学生はいません。</p>}
        {students && students.length > 0 && (
          <ul className="student-list">
            {students.map((s) => (
              <li key={s.id}>
                <button type="button" className="student-row" aria-expanded={editing === s.id} onClick={() => edit(s)}>
                  <span className="student-no">{s.number ?? '—'}</span>
                  <span className="teacher-main">
                    <b>{s.name}</b>
                    <small>{s.name !== s.originalName && `${s.originalName}・`}{s.email}</small>
                  </span>
                  <span className="student-edit">{editing === s.id ? '閉じる' : '編集'}</span>
                </button>
                {editing === s.id && (
                  <form className="student-form stack-tight" onSubmit={(e) => save(e, s)}>
                    <label>出席番号(なくてもかまいません)
                      <input inputMode="numeric" value={number} onChange={(e) => setNumber(e.target.value)} placeholder="例: 12" />
                    </label>
                    {sameNumber && <p className="hint">同じ番号の学生がいます。</p>}
                    <label>表示名(空にすると元の名前に戻ります)
                      <input value={name} maxLength={50} onChange={(e) => setName(e.target.value)} placeholder={s.originalName} />
                    </label>
                    <button type="submit" className="btn primary wide" disabled={busy}>保存</button>
                    <button type="button" className="btn wide danger-outline" disabled={busy} onClick={() => kick(s)}>この授業から外す</button>
                  </form>
                )}
              </li>
            ))}
          </ul>
        )}
        <ErrorText error={error} />
      </div>
    </Sheet>
  )
}
