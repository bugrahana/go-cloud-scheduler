package data

import (
	"errors"
	"strconv"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("record not found")

// Store wraps a *gorm.DB and exposes typed data operations.
type Store struct {
	db *gorm.DB
}

// OpenPostgres connects to Postgres and migrates the schema.
func OpenPostgres(dsn string) (*Store, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, err
	}
	return newStore(db)
}

// OpenSQLite opens a (pure-Go) SQLite database; ":memory:" is great for tests.
func OpenSQLite(path string) (*Store, error) {
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	return newStore(db)
}

func newStore(db *gorm.DB) (*Store, error) {
	if err := db.AutoMigrate(&User{}, &Group{}, &GroupMember{}, &Schedule{}, &Job{}); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// DB exposes the underlying gorm handle.
func (s *Store) DB() *gorm.DB { return s.db }

// Ping verifies database connectivity.
func (s *Store) Ping() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Ping()
}

// ---- Users ----

func (s *Store) CreateUser(u *User) error { return s.db.Create(u).Error }

func (s *Store) GetUserByUsername(username string) (*User, error) {
	var u User
	err := s.db.Where("username = ?", username).First(&u).Error
	return wrap(&u, err)
}

func (s *Store) GetUserByToken(token string) (*User, error) {
	var u User
	err := s.db.Where("token = ?", token).First(&u).Error
	return wrap(&u, err)
}

func (s *Store) ListUsers() ([]User, error) {
	var us []User
	err := s.db.Order("username").Find(&us).Error
	return us, err
}

func (s *Store) SaveUser(u *User) error { return s.db.Save(u).Error }

func (s *Store) DeleteUser(id string) error {
	res := s.db.Where("id = ?", id).Delete(&User{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Groups ----

func (s *Store) CreateGroup(g *Group) error { return s.db.Create(g).Error }

func (s *Store) ListGroups() ([]Group, error) {
	var gs []Group
	err := s.db.Order("name").Find(&gs).Error
	return gs, err
}

func (s *Store) GetGroup(id uint) (*Group, error) {
	var g Group
	err := s.db.First(&g, id).Error
	return wrap(&g, err)
}

// DeleteGroup removes a group, its members (cascade), and any schedules that
// target the group, so no orphaned schedules are left behind.
func (s *Store) DeleteGroup(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		gid := strconv.FormatUint(uint64(id), 10)
		if err := tx.Where("target_type = ? AND target_id = ?", TargetGroup, gid).Delete(&Schedule{}).Error; err != nil {
			return err
		}
		return tx.Select("Members").Delete(&Group{ID: id}).Error
	})
}

func (s *Store) SetGroupMembers(groupID uint, instanceIDs []string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("group_id = ?", groupID).Delete(&GroupMember{}).Error; err != nil {
			return err
		}
		for _, id := range instanceIDs {
			if err := tx.Create(&GroupMember{GroupID: groupID, InstanceID: id}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) GroupMemberIDs(groupID uint) ([]string, error) {
	var ms []GroupMember
	if err := s.db.Where("group_id = ?", groupID).Order("instance_id").Find(&ms).Error; err != nil {
		return nil, err
	}
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.InstanceID
	}
	return ids, nil
}

// ---- Schedules ----

func (s *Store) CreateSchedule(sc *Schedule) error { return s.db.Create(sc).Error }

func (s *Store) ListSchedules() ([]Schedule, error) {
	var scs []Schedule
	err := s.db.Order("id").Find(&scs).Error
	return scs, err
}

func (s *Store) GetSchedule(id uint) (*Schedule, error) {
	var sc Schedule
	err := s.db.First(&sc, id).Error
	return wrap(&sc, err)
}

func (s *Store) SaveSchedule(sc *Schedule) error { return s.db.Save(sc).Error }

func (s *Store) DeleteSchedule(id uint) error { return s.db.Delete(&Schedule{}, id).Error }

// DueSchedules returns enabled schedules whose NextRunAt is due. The time
// comparison is done in Go (not SQL) so it is correct regardless of how the
// driver stores timezones.
func (s *Store) DueSchedules(now time.Time) ([]Schedule, error) {
	var all []Schedule
	if err := s.db.Where("enabled = ? AND next_run_at IS NOT NULL", true).
		Order("next_run_at").Find(&all).Error; err != nil {
		return nil, err
	}
	due := make([]Schedule, 0, len(all))
	for _, sc := range all {
		if sc.NextRunAt != nil && !sc.NextRunAt.After(now) {
			due = append(due, sc)
		}
	}
	return due, nil
}

// ---- Jobs ----

func (s *Store) CreateJob(j *Job) error { return s.db.Create(j).Error }

func (s *Store) SaveJob(j *Job) error { return s.db.Save(j).Error }

func (s *Store) ListJobs(limit int) ([]Job, error) {
	var js []Job
	q := s.db.Order("created_at DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Find(&js).Error
	return js, err
}

func (s *Store) GetJob(id string) (*Job, error) {
	var j Job
	err := s.db.Where("id = ?", id).First(&j).Error
	return wrap(&j, err)
}

func wrap[T any](v *T, err error) (*T, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}
