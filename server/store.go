package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrAlreadyWaiting = errors.New("already waiting")
	ErrSlotTaken      = errors.New("slot taken")
)

type Store struct{ db *gorm.DB }

func openStore(dsn string) (*Store, error) {
	var (
		db  *gorm.DB
		err error
	)
	// コンテナ起動直後は MySQL がまだ立ち上がっていないことがあるので待つ
	for i := 0; i < 30; i++ {
		db, err = gorm.Open(mysql.Open(dsn), &gorm.Config{
			NowFunc:        func() time.Time { return time.Now().UTC() },
			TranslateError: true, // 重複キーを gorm.ErrDuplicatedKey にする
			// 「見つからない」は正常な分岐でも起きるのでログに出さない
			Logger: logger.New(log.New(os.Stdout, "\n", log.LstdFlags), logger.Config{
				SlowThreshold: 200 * time.Millisecond, LogLevel: logger.Warn, IgnoreRecordNotFoundError: true,
			}),
		})
		if err == nil {
			break
		}
		log.Printf("DB 接続待ち: %v", err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		return nil, err
	}
	if err := migrateMemosToLessons(db); err != nil {
		return nil, fmt.Errorf("メモの移行: %w", err)
	}
	if err := db.AutoMigrate(allModels...); err != nil {
		return nil, err
	}
	// 時間帯の表がなかったころのルームは、ルームの曜日・時限を1つ目の時間帯として登録する
	if err := db.Exec(`INSERT INTO room_slots (room_id, day_of_week, period, period_end)
		SELECT r.id, r.day_of_week, r.period, GREATEST(r.period_end, r.period) FROM rooms r
		WHERE NOT EXISTS (SELECT 1 FROM room_slots s WHERE s.room_id = r.id)`).Error; err != nil {
		return nil, fmt.Errorf("時間帯の移行: %w", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)
	return &Store{db: db}, nil
}

// 以前は呼び出しごとにメモを作っていたので、授業日の列を足し、同じ授業日のメモを1枚にまとめる。
// AutoMigrate が一意インデックスを作る前に済ませておく必要がある(重複があると作れない)
func migrateMemosToLessons(db *gorm.DB) error {
	m := db.Migrator()
	if !m.HasTable(&Memo{}) || m.HasColumn(&Memo{}, "LessonDate") {
		return nil
	}
	log.Println("メモを授業ごとの1枚にまとめています")
	return db.Transaction(func(tx *gorm.DB) error {
		for _, q := range []string{
			`ALTER TABLE memos ADD COLUMN lesson_date CHAR(10) NOT NULL DEFAULT ''`,
			`ALTER TABLE memos ADD COLUMN updated_at DATETIME(3) NULL`,
			`UPDATE memos SET lesson_date = DATE_FORMAT(CONVERT_TZ(created_at, '+00:00', '+09:00'), '%Y-%m-%d'), updated_at = created_at`,
			`SET SESSION group_concat_max_len = 1048576`,
			// 同じ授業日のメモは、本文を時刻順に改行でつないで、いちばん新しい1枚に残す
			`UPDATE memos m JOIN (
				SELECT MAX(id) AS id, GROUP_CONCAT(body ORDER BY created_at SEPARATOR '\n') AS body, MAX(created_at) AS updated
				FROM memos GROUP BY room_id, student_id, lesson_date HAVING COUNT(*) > 1
			) g ON m.id = g.id SET m.body = g.body, m.updated_at = g.updated`,
			`DELETE m FROM memos m JOIN (
				SELECT room_id, student_id, lesson_date, MAX(id) AS keep_id
				FROM memos GROUP BY room_id, student_id, lesson_date HAVING COUNT(*) > 1
			) g ON m.room_id = g.room_id AND m.student_id = g.student_id AND m.lesson_date = g.lesson_date AND m.id <> g.keep_id`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func now() time.Time { return time.Now().UTC() }

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// ---------- users ----------

// ユーザーを ID で作成・更新する。
// 同じメールアドレスの別ユーザー(開発用ログインで作ったものなど)がいたら、
// その人のルーム・受講登録・呼び出し・メモ・通知の登録をこのユーザーに引き継いでから削除する。
// (email は一意なので、そのままだと新しいユーザーを作れず、古いユーザーが更新されてしまう)
func (s *Store) UpsertUser(ctx context.Context, u *User) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old User
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("email = ? AND id <> ?", u.Email, u.ID).First(&old).Error
		merging := err == nil
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if merging {
			// メールアドレスを空けてから新しいユーザーを作る
			if err := tx.Model(&User{}).Where("id = ?", old.ID).Update("email", "merged:"+old.ID).Error; err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"email", "name", "role"}),
		}).Create(u).Error; err != nil {
			return err
		}
		if !merging {
			return nil
		}
		for _, q := range []string{
			"UPDATE rooms SET owner_id = ? WHERE owner_id = ?",
			"UPDATE IGNORE enrollments SET user_id = ? WHERE user_id = ?", // 両方で参加済みのルームは新しい方を残す
			"UPDATE calls SET student_id = ? WHERE student_id = ?",
			"UPDATE IGNORE memos SET student_id = ? WHERE student_id = ?",
			"UPDATE push_subscriptions SET user_id = ? WHERE user_id = ?",
		} {
			if err := tx.Exec(q, u.ID, old.ID).Error; err != nil {
				return err
			}
		}
		// 引き継げずに残ったもの(重複分)を消してから古いユーザーを削除する
		for _, q := range []string{
			"DELETE FROM enrollments WHERE user_id = ?",
			"DELETE FROM memos WHERE student_id = ?",
		} {
			if err := tx.Exec(q, old.ID).Error; err != nil {
				return err
			}
		}
		if err := tx.Delete(&User{}, "id = ?", old.ID).Error; err != nil {
			return err
		}
		log.Printf("ユーザー %s(%s)のデータを %s に引き継ぎました", old.ID, u.Email, u.ID)
		return nil
	})
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	var u User
	if err := s.db.WithContext(ctx).First(&u, "email = ?", email).Error; err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	var u User
	if err := s.db.WithContext(ctx).First(&u, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

// ---------- rooms ----------

func fillOwner(rooms []Room) []*Room {
	out := make([]*Room, len(rooms))
	for i := range rooms {
		rooms[i].OwnerName = rooms[i].Owner.Name
		out[i] = &rooms[i]
	}
	return out
}

// 時間帯は月曜1限から順に読み込む
func preloadSlots(db *gorm.DB) *gorm.DB {
	return db.Order("CASE WHEN day_of_week = 0 THEN 7 ELSE day_of_week END, period")
}

// 同じ先生のルームで、どれかの時間帯が重なるものを探す(exceptID は自分自身を除くため)
func overlappingRoom(tx *gorm.DB, r *Room, exceptID string) (*Room, error) {
	var rooms []Room
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Slots", preloadSlots).
		Where("owner_id = ? AND id <> ?", r.OwnerID, exceptID).
		Find(&rooms).Error; err != nil {
		return nil, err
	}
	for i := range rooms {
		if o := &rooms[i]; r.Overlaps(o) {
			return o, nil
		}
	}
	return nil, nil
}

// 時限が重なるルームがあるときのエラー
type SlotTakenError struct{ Room *Room }

func (e *SlotTakenError) Error() string        { return "slot taken" }
func (e *SlotTakenError) Is(target error) bool { return target == ErrSlotTaken }

func (s *Store) CreateRoom(ctx context.Context, r *Room) error {
	r.ID = newID()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if o, err := overlappingRoom(tx, r, ""); err != nil {
			return err
		} else if o != nil {
			return &SlotTakenError{Room: o}
		}
		err := tx.Omit("Owner").Create(r).Error
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ErrSlotTaken
		}
		return err
	})
}

// 科目名・クラス名・曜日・時限を変更する(メモや受講登録はそのまま)
func (s *Store) UpdateRoom(ctx context.Context, r *Room) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if o, err := overlappingRoom(tx, r, r.ID); err != nil {
			return err
		} else if o != nil {
			return &SlotTakenError{Room: o}
		}
		err := tx.Model(&Room{}).Where("id = ?", r.ID).Updates(map[string]any{
			"subject": r.Subject, "class_name": r.ClassName,
			"day_of_week": r.DayOfWeek, "period": r.Period, "period_end": r.PeriodEnd,
		}).Error
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ErrSlotTaken
		} else if err != nil {
			return err
		}
		// 時間帯は入れ替える
		if err := tx.Where("room_id = ?", r.ID).Delete(&RoomSlot{}).Error; err != nil {
			return err
		}
		return tx.Create(&r.Slots).Error
	})
}

func (s *Store) GetRoom(ctx context.Context, id string) (*Room, error) {
	var r Room
	if err := s.db.WithContext(ctx).Preload("Owner").Preload("Slots", preloadSlots).First(&r, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	r.OwnerName = r.Owner.Name
	return &r, nil
}

func (s *Store) ListRoomsByOwner(ctx context.Context, ownerID string) ([]*Room, error) {
	var rooms []Room
	err := s.db.WithContext(ctx).Preload("Owner").Preload("Slots", preloadSlots).
		Where("owner_id = ?", ownerID).Order("day_of_week, period").Find(&rooms).Error
	return fillOwner(rooms), err
}

func (s *Store) ListEnrolledRooms(ctx context.Context, userID string) ([]*Room, error) {
	var rooms []Room
	err := s.db.WithContext(ctx).Preload("Owner").Preload("Slots", preloadSlots).
		Joins("JOIN enrollments e ON e.room_id = rooms.id").
		Where("e.user_id = ?", userID).Order("rooms.day_of_week, rooms.period").Find(&rooms).Error
	return fillOwner(rooms), err
}

// 手動の開始・終了を保存する(nil は解除)
func (s *Store) SetManualState(ctx context.Context, id string, openUntil, closedUntil *time.Time) error {
	return s.db.WithContext(ctx).Model(&Room{}).Where("id = ?", id).
		Updates(map[string]any{"open_until": openUntil, "closed_until": closedUntil}).Error
}

func (s *Store) DeleteRoom(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Delete(&Room{}, "id = ?", id).Error
}

func (s *Store) Enroll(ctx context.Context, roomID, userID string) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Omit("User").Create(&Enrollment{RoomID: roomID, UserID: userID}).Error
}

// ---------- 担当の先生(招待) ----------

// 先生のルーム: 自分で作ったルームと、招待されて担当しているルーム
func (s *Store) ListTeacherRooms(ctx context.Context, userID string) ([]*Room, error) {
	var rooms []Room
	err := s.db.WithContext(ctx).Preload("Owner").Preload("Slots", preloadSlots).
		Where("owner_id = ? OR id IN (SELECT room_id FROM room_teachers WHERE user_id = ?)", userID, userID).
		Order("day_of_week, period").Find(&rooms).Error
	return fillOwner(rooms), err
}

func (s *Store) IsRoomTeacher(ctx context.Context, roomID, userID string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&RoomTeacher{}).Where("room_id = ? AND user_id = ?", roomID, userID).Count(&n).Error
	return n > 0, err
}

func (s *Store) AddRoomTeacher(ctx context.Context, roomID, userID string) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Omit("User").Create(&RoomTeacher{RoomID: roomID, UserID: userID}).Error
}

func (s *Store) RemoveRoomTeacher(ctx context.Context, roomID, userID string) error {
	return s.db.WithContext(ctx).Where("room_id = ? AND user_id = ?", roomID, userID).Delete(&RoomTeacher{}).Error
}

// 招待された先生(招待された順)
func (s *Store) ListRoomTeachers(ctx context.Context, roomID string) ([]User, error) {
	var users []User
	err := s.db.WithContext(ctx).Joins("JOIN room_teachers t ON t.user_id = users.id").
		Where("t.room_id = ?", roomID).Order("t.created_at").Find(&users).Error
	return users, err
}

// 通知を送る先生: ルームを作った先生と、招待された先生
func (s *Store) RoomStaffIDs(ctx context.Context, r *Room) ([]string, error) {
	var ids []string
	if err := s.db.WithContext(ctx).Model(&RoomTeacher{}).Where("room_id = ?", r.ID).Pluck("user_id", &ids).Error; err != nil {
		return nil, err
	}
	return append([]string{r.OwnerID}, ids...), nil
}

// 招待リンクのトークン。まだなければ作る
func (s *Store) InviteToken(ctx context.Context, r *Room) (string, error) {
	if r.InviteToken != nil && *r.InviteToken != "" {
		return *r.InviteToken, nil
	}
	return s.ResetInviteToken(ctx, r)
}

// 招待リンクを作り直す(前のリンクは使えなくなる)
func (s *Store) ResetInviteToken(ctx context.Context, r *Room) (string, error) {
	token := newID() + newID()[:8]
	if err := s.db.WithContext(ctx).Model(&Room{}).Where("id = ?", r.ID).Update("invite_token", token).Error; err != nil {
		return "", err
	}
	r.InviteToken = &token
	return token, nil
}

func (s *Store) RoomByInviteToken(ctx context.Context, token string) (*Room, error) {
	var r Room
	if token == "" {
		return nil, ErrNotFound
	}
	if err := s.db.WithContext(ctx).Preload("Owner").Preload("Slots", preloadSlots).First(&r, "invite_token = ?", token).Error; err != nil {
		return nil, notFound(err)
	}
	r.OwnerName = r.Owner.Name
	return &r, nil
}

// ---------- トイレ ----------

// トイレに行っている扱いにする。すでに行っていれば false(先生への通知を重ねないため)
func (s *Store) SetToilet(ctx context.Context, roomID, userID string) (bool, error) {
	res := s.db.WithContext(ctx).Model(&Enrollment{}).
		Where("room_id = ? AND user_id = ? AND (toilet_since IS NULL OR toilet_since < ?)", roomID, userID, now().Add(-toiletStale)).
		Update("toilet_since", now())
	return res.RowsAffected > 0, res.Error
}

// いまトイレに行っているか。「戻りました」を押し忘れたままの古いものは数えない
func (s *Store) IsInToilet(ctx context.Context, roomID, userID string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&Enrollment{}).
		Where("room_id = ? AND user_id = ? AND toilet_since >= ?", roomID, userID, now().Add(-toiletStale)).
		Count(&n).Error
	return n > 0, err
}

// 戻った(授業の終了のときは userID を空にして全員分)
func (s *Store) ClearToilet(ctx context.Context, roomID, userID string) error {
	q := s.db.WithContext(ctx).Model(&Enrollment{}).Where("room_id = ? AND toilet_since IS NOT NULL", roomID)
	if userID != "" {
		q = q.Where("user_id = ?", userID)
	}
	return q.Update("toilet_since", nil).Error
}

// トイレに行っている学生(行った順)。「戻りました」を押し忘れたままの古いものは数えない
func (s *Store) ToiletList(ctx context.Context, roomID string) ([]ToiletView, error) {
	var es []Enrollment
	err := s.db.WithContext(ctx).Preload("User").
		Where("room_id = ? AND toilet_since >= ?", roomID, now().Add(-toiletStale)).
		Order("toilet_since").Find(&es).Error
	views := make([]ToiletView, len(es))
	for i, e := range es {
		views[i] = ToiletView{StudentID: e.UserID, StudentName: displayName(e, e.User.Name), StudentNumber: e.StudentNumber, Since: *e.ToiletSince}
	}
	return views, err
}

// 押し忘れなどで、これより前から「トイレ中」のままのものは無効とみなす
const toiletStale = 2 * time.Hour

func (s *Store) IsEnrolled(ctx context.Context, roomID, userID string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&Enrollment{}).
		Where("room_id = ? AND user_id = ?", roomID, userID).Count(&n).Error
	return n > 0, err
}

// 授業から抜ける。待っている呼び出しは取り消す(取り消したら true)
func (s *Store) Unenroll(ctx context.Context, roomID, userID string) (bool, error) {
	cancelled := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Call{}).
			Where("room_id = ? AND student_id = ? AND status = ?", roomID, userID, "WAITING").
			Updates(map[string]any{"status": "CANCELLED", "resolved_at": now()})
		if res.Error != nil {
			return res.Error
		}
		cancelled = res.RowsAffected > 0
		return tx.Where("room_id = ? AND user_id = ?", roomID, userID).Delete(&Enrollment{}).Error
	})
	return cancelled, err
}

// ---------- calls ----------

// 待機中の呼び出しを順番(id 昇順)で返す
func (s *Store) WaitingCalls(ctx context.Context, roomID string) ([]CallView, error) {
	var calls []Call
	if err := s.db.WithContext(ctx).Preload("Student").
		Where("room_id = ? AND status = ?", roomID, "WAITING").Order("id").Find(&calls).Error; err != nil {
		return nil, err
	}
	overrides, err := s.studentOverrides(ctx, roomID)
	if err != nil {
		return nil, err
	}
	views := make([]CallView, len(calls))
	for i, c := range calls {
		e := overrides[c.StudentID]
		views[i] = CallView{ID: c.ID, StudentID: c.StudentID, StudentName: displayName(e, c.Student.Name), StudentNumber: e.StudentNumber, Type: c.Type, CreatedAt: c.CreatedAt}
	}
	return views, nil
}

func (s *Store) CreateCall(ctx context.Context, roomID, studentID, typ string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var n int64
		// 同じ学生の二重呼び出しを防ぐ(行ロック)
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&Call{}).
			Where("room_id = ? AND student_id = ? AND status = ?", roomID, studentID, "WAITING").
			Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrAlreadyWaiting
		}
		return tx.Omit("Student").Create(&Call{RoomID: roomID, StudentID: studentID, Type: typ, Status: "WAITING"}).Error
	})
}

func (s *Store) CancelMyCall(ctx context.Context, roomID, studentID string) (bool, error) {
	res := s.db.WithContext(ctx).Model(&Call{}).
		Where("room_id = ? AND student_id = ? AND status = ?", roomID, studentID, "WAITING").
		Updates(map[string]any{"status": "CANCELLED", "resolved_at": now()})
	return res.RowsAffected > 0, res.Error
}

// 対応済にする。メモはこの授業(lessonDate)の1枚に上書き保存し、空にしたら削除する
func (s *Store) FinishCall(ctx context.Context, roomID string, callID int64, memo, lessonDate string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var c Call
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND room_id = ? AND status = ?", callID, roomID, "WAITING").Error; err != nil {
			return notFound(err)
		}
		t := now()
		if err := tx.Model(&c).Updates(map[string]any{"status": "DONE", "resolved_at": t}).Error; err != nil {
			return err
		}
		if memo == "" {
			return tx.Where("room_id = ? AND student_id = ? AND lesson_date = ?", roomID, c.StudentID, lessonDate).
				Delete(&Memo{}).Error
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "room_id"}, {Name: "student_id"}, {Name: "lesson_date"}},
			DoUpdates: clause.AssignmentColumns([]string{"body", "call_id", "updated_at"}),
		}).Omit("Student", "Call").Create(&Memo{
			RoomID: roomID, StudentID: c.StudentID, LessonDate: lessonDate, CallID: &c.ID, Body: memo, CreatedAt: t, UpdatedAt: t,
		}).Error
	})
}

// 先頭の学生について、この授業のメモと呼び出し回数を埋める(先生の画面用)
func (s *Store) FillLessonInfo(ctx context.Context, roomID, lessonDate string, lessonStart time.Time, calls []CallView) error {
	if len(calls) == 0 {
		return nil
	}
	ids := make([]string, len(calls))
	for i, c := range calls {
		ids[i] = c.StudentID
	}
	var memos []Memo
	if err := s.db.WithContext(ctx).Where("room_id = ? AND lesson_date = ? AND student_id IN ?", roomID, lessonDate, ids).
		Find(&memos).Error; err != nil {
		return err
	}
	var counts []struct {
		StudentID string
		N         int
	}
	if err := s.db.WithContext(ctx).Model(&Call{}).Select("student_id, COUNT(*) AS n").
		Where("room_id = ? AND student_id IN ? AND created_at >= ? AND status <> ?", roomID, ids, lessonStart, "CANCELLED").
		Group("student_id").Scan(&counts).Error; err != nil {
		return err
	}
	memoBy := map[string]string{}
	for _, m := range memos {
		memoBy[m.StudentID] = m.Body
	}
	countBy := map[string]int{}
	for _, c := range counts {
		countBy[c.StudentID] = c.N
	}
	for i := range calls {
		calls[i].Memo = memoBy[calls[i].StudentID]
		calls[i].CallsToday = countBy[calls[i].StudentID]
	}
	return nil
}

func (s *Store) RoomsWithWaitingCalls(ctx context.Context) ([]string, error) {
	var ids []string
	err := s.db.WithContext(ctx).Model(&Call{}).Where("status = ?", "WAITING").Distinct().Pluck("room_id", &ids).Error
	return ids, err
}

func (s *Store) CancelAllWaiting(ctx context.Context, roomID string) error {
	return s.db.WithContext(ctx).Model(&Call{}).
		Where("room_id = ? AND status = ?", roomID, "WAITING").
		Updates(map[string]any{"status": "CANCELLED", "resolved_at": now()}).Error
}

// ---------- memos ----------

// date は授業日(JST "YYYY-MM-DD")。空なら全件
func (s *Store) ListMemos(ctx context.Context, roomID, date string) ([]MemoView, error) {
	q := s.db.WithContext(ctx).Joins("Student").Preload("Call").Where("memos.room_id = ?", roomID)
	if date != "" {
		q = q.Where("memos.lesson_date = ?", date)
	}
	var memos []Memo
	if err := q.Order("memos.lesson_date DESC, Student.email").Find(&memos).Error; err != nil {
		return nil, err
	}
	overrides, err := s.studentOverrides(ctx, roomID)
	if err != nil {
		return nil, err
	}
	views := make([]MemoView, len(memos))
	for i, m := range memos {
		e := overrides[m.StudentID] // 授業を抜けた学生は、アカウントの名前で出る
		v := MemoView{ID: m.ID, StudentID: m.StudentID, StudentName: displayName(e, m.Student.Name), StudentNumber: e.StudentNumber, StudentEmail: m.Student.Email,
			Body: m.Body, LessonDate: m.LessonDate, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
		if m.Call != nil {
			t := m.Call.Type
			v.CallType = &t
		}
		views[i] = v
	}
	return views, nil
}

func (s *Store) MemoDates(ctx context.Context, roomID string) ([]string, error) {
	dates := []string{}
	err := s.db.WithContext(ctx).Model(&Memo{}).Where("room_id = ?", roomID).
		Distinct().Order("lesson_date DESC").Pluck("lesson_date", &dates).Error
	return dates, err
}

// ---------- push subscriptions ----------

func (s *Store) SavePushSub(ctx context.Context, userID string, in *PushSubInput) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "endpoint"}},
		DoUpdates: clause.AssignmentColumns([]string{"user_id", "p256dh", "auth"}),
	}).Omit("User").Create(&PushSubscription{UserID: userID, Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth}).Error
}

func (s *Store) PushSubs(ctx context.Context, userID string) ([]PushSubscription, error) {
	var subs []PushSubscription
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).Find(&subs).Error
	return subs, err
}

// 自分の購読だけを消す(ほかの人の端末の登録は消せない)
func (s *Store) DeleteMyPushSub(ctx context.Context, userID, endpoint string) error {
	return s.db.WithContext(ctx).Where("user_id = ? AND endpoint = ?", userID, endpoint).Delete(&PushSubscription{}).Error
}

func (s *Store) DeletePushSub(ctx context.Context, endpoint string) error {
	return s.db.WithContext(ctx).Where("endpoint = ?", endpoint).Delete(&PushSubscription{}).Error
}
