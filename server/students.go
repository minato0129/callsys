package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// 参加している学生の管理(一覧・出席番号・表示名・授業から外す)。
// 番号と表示名はルーム × 学生(受講登録)に持つ。クラスが違えば番号も違うため

const (
	maxStudentNumber = 9999
	maxDisplayName   = 50
)

type StudentView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`         // 画面に出す名前(先生が変えていれば、その名前)
	OriginalName string `json:"originalName"` // アカウントの名前
	Email        string `json:"email"`
	Number       *int   `json:"number"` // 出席番号(なければ null)
}

// 先生が付けた表示名があればそれ、なければアカウントの名前
func displayName(e Enrollment, original string) string {
	if e.DisplayName != "" {
		return e.DisplayName
	}
	return original
}

// 通知の文で使う名前(番号があれば前に付ける)
func studentLabel(number *int, name string) string {
	if number == nil {
		return name
	}
	return fmt.Sprintf("%d.%s", *number, name)
}

// 番号か表示名を付けた受講登録を、学生 ID で引けるようにする
func (s *Store) studentOverrides(ctx context.Context, roomID string) (map[string]Enrollment, error) {
	var es []Enrollment
	if err := s.db.WithContext(ctx).
		Where("room_id = ? AND (student_number IS NOT NULL OR display_name <> '')", roomID).
		Find(&es).Error; err != nil {
		return nil, err
	}
	out := make(map[string]Enrollment, len(es))
	for _, e := range es {
		out[e.UserID] = e
	}
	return out, nil
}

// 参加している学生(番号順。番号がない学生はそのあとに名前順)
func (s *Store) ListStudents(ctx context.Context, roomID string) ([]StudentView, error) {
	var es []Enrollment
	if err := s.db.WithContext(ctx).Preload("User").Where("room_id = ?", roomID).Find(&es).Error; err != nil {
		return nil, err
	}
	views := make([]StudentView, len(es))
	for i, e := range es {
		views[i] = StudentView{ID: e.UserID, Name: displayName(e, e.User.Name), OriginalName: e.User.Name, Email: e.User.Email, Number: e.StudentNumber}
	}
	sortStudents(views)
	return views, nil
}

func sortStudents(v []StudentView) {
	sort.SliceStable(v, func(i, j int) bool {
		a, b := v[i], v[j]
		switch {
		case a.Number != nil && b.Number != nil && *a.Number != *b.Number:
			return *a.Number < *b.Number
		case (a.Number == nil) != (b.Number == nil):
			return a.Number != nil
		case a.Name != b.Name:
			return a.Name < b.Name
		default:
			return a.Email < b.Email
		}
	})
}

func (s *Store) GetEnrollment(ctx context.Context, roomID, userID string) (*Enrollment, error) {
	var e Enrollment
	if err := s.db.WithContext(ctx).Preload("User").First(&e, "room_id = ? AND user_id = ?", roomID, userID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) SetStudentLabel(ctx context.Context, roomID, userID string, number *int, name string) error {
	return s.db.WithContext(ctx).Model(&Enrollment{}).
		Where("room_id = ? AND user_id = ?", roomID, userID).
		Updates(map[string]any{"student_number": number, "display_name": name}).Error
}

// ---------- handlers ----------

// GET /api/rooms/:id/students
func (app *App) handleListStudents(c echo.Context) error {
	room, err := app.staffRoom(c)
	if err != nil {
		return err
	}
	students, err := app.store.ListStudents(c.Request().Context(), room.ID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, students)
}

// このルームに参加している学生(パスの :studentId)
func (app *App) roomStudent(c echo.Context, roomID string) (*Enrollment, error) {
	e, err := app.store.GetEnrollment(c.Request().Context(), roomID, pathParam(c, "studentId"))
	if errors.Is(err, ErrNotFound) {
		return nil, echo.NewHTTPError(http.StatusNotFound, "この学生は授業に参加していません")
	}
	return e, err
}

// PATCH /api/rooms/:id/students/:studentId 出席番号と表示名を保存する。
// number が null なら番号なし。displayName が空なら、アカウントの名前に戻す
func (app *App) handleUpdateStudent(c echo.Context) error {
	room, err := app.staffRoom(c)
	if err != nil {
		return err
	}
	var in struct {
		Number      *int   `json:"number"`
		DisplayName string `json:"displayName"`
	}
	if err := c.Bind(&in); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "入力が不正です")
	}
	if in.Number != nil && (*in.Number < 1 || *in.Number > maxStudentNumber) {
		return echo.NewHTTPError(http.StatusBadRequest, fmt.Sprintf("番号は 1〜%d で入力してください", maxStudentNumber))
	}
	name := strings.TrimSpace(in.DisplayName)
	if utf8.RuneCountInString(name) > maxDisplayName {
		return echo.NewHTTPError(http.StatusBadRequest, fmt.Sprintf("表示名は %d 文字までです", maxDisplayName))
	}
	e, err := app.roomStudent(c, room.ID)
	if err != nil {
		return err
	}
	if name == e.User.Name {
		name = ""
	}
	if err := app.store.SetStudentLabel(c.Request().Context(), room.ID, e.UserID, in.Number, name); err != nil {
		return err
	}
	app.hub.publish(room.ID)
	return c.NoContent(http.StatusNoContent)
}

// DELETE /api/rooms/:id/students/:studentId 学生を授業から外す。呼び出し中なら取り消す。
// メモは残る。学生は QR コードを読み直せば、また参加できる
func (app *App) handleKickStudent(c echo.Context) error {
	room, err := app.staffRoom(c)
	if err != nil {
		return err
	}
	e, err := app.roomStudent(c, room.ID)
	if err != nil {
		return err
	}
	if err := app.leave(c.Request().Context(), room.ID, e.UserID); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}
