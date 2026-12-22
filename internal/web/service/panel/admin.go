package panel

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const minAdminPasswordLength = 8

// AdminService manages the restricted admins. The main admin is not editable here.
type AdminService struct {
	clientService service.ClientService
}

type AdminView struct {
	Id          int      `json:"id" example:"2"`
	Username    string   `json:"username" example:"reseller1"`
	Disabled    bool     `json:"disabled" example:"false"`
	Permissions []string `json:"permissions" example:"[\"client.create\",\"client.edit\"]"`
	InboundIds  []int    `json:"inboundIds" example:"[3,5]"`
	ClientCount int      `json:"clientCount" example:"120"`
}

// AdminRequest creates or replaces a restricted admin; an empty password keeps the stored one on update.
type AdminRequest struct {
	Username    string   `json:"username" example:"reseller1"`
	Password    string   `json:"password" example:"a-long-password"`
	Disabled    bool     `json:"disabled" example:"false"`
	Permissions []string `json:"permissions" example:"[\"client.create\",\"client.edit\"]"`
	InboundIds  []int    `json:"inboundIds" example:"[3,5]"`
}

func requireFreeUsername(tx *gorm.DB, username string, exceptID int) error {
	var taken int64
	if err := tx.Model(&model.User{}).Where("LOWER(username) = LOWER(?) AND id <> ?", username, exceptID).Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return errors.New("this username is already in use")
	}
	return nil
}

func (r *AdminRequest) normalize(tx *gorm.DB) error {
	r.Username = strings.TrimSpace(r.Username)
	if r.Username == "" || len(r.Username) > MaxUsernameLength {
		return fmt.Errorf("username must have 1 to %d bytes", MaxUsernameLength)
	}
	for _, p := range r.Permissions {
		if !slices.Contains(model.AdminPermissions(), p) {
			return fmt.Errorf("unknown permission %q", p)
		}
	}
	slices.Sort(r.Permissions)
	r.Permissions = slices.Compact(r.Permissions)
	slices.Sort(r.InboundIds)
	r.InboundIds = slices.Compact(r.InboundIds)
	var known []int
	if err := tx.Model(&model.Inbound{}).Pluck("id", &known).Error; err != nil {
		return err
	}
	for _, id := range r.InboundIds {
		if !slices.Contains(known, id) {
			return fmt.Errorf("inbound %d does not exist", id)
		}
	}
	return nil
}

func hashAdminPassword(password string) (string, error) {
	if len(password) < minAdminPasswordLength {
		return "", fmt.Errorf("password must have at least %d characters", minAdminPasswordLength)
	}
	return crypto.HashPasswordAsBcrypt(password)
}

func (s *AdminService) List() ([]AdminView, error) {
	var users []model.User
	db := database.GetDB()
	if err := db.Where("role <> ?", model.UserRoleOwner).Order("id").Find(&users).Error; err != nil {
		return nil, err
	}
	var counts []struct{ UserId, N int }
	if err := db.Table("client_owners co").Joins("JOIN clients c ON c.id = co.client_id").
		Select("co.user_id AS user_id, COUNT(*) AS n").Group("co.user_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	byUser := make(map[int]int, len(counts))
	for _, c := range counts {
		byUser[c.UserId] = c.N
	}
	out := make([]AdminView, 0, len(users))
	for _, u := range users {
		out = append(out, AdminView{
			Id: u.Id, Username: u.Username, Disabled: u.Disabled, ClientCount: byUser[u.Id],
			Permissions: append([]string{}, u.Permissions...), InboundIds: append([]int{}, u.InboundIds...),
		})
	}
	return out, nil
}

func (s *AdminService) Create(req AdminRequest) (int, error) {
	hash, err := hashAdminPassword(req.Password)
	if err != nil {
		return 0, err
	}
	user := &model.User{Password: hash}
	err = database.GetDB().Transaction(func(tx *gorm.DB) error {
		if err := req.normalize(tx); err != nil {
			return err
		}
		if err := requireFreeUsername(tx, req.Username, 0); err != nil {
			return err
		}
		user.Username, user.Disabled = req.Username, req.Disabled
		user.Permissions, user.InboundIds = req.Permissions, req.InboundIds
		return tx.Create(user).Error
	})
	return user.Id, err
}

func restrictedAdmin(tx *gorm.DB, id int) (*model.User, error) {
	user := &model.User{}
	err := tx.Where("id = ? AND role <> ?", id, model.UserRoleOwner).Take(user).Error
	if database.IsNotFound(err) {
		return nil, errors.New("admin not found")
	}
	return user, err
}

// Update replaces the admin and ends every session it holds.
func (s *AdminService) Update(id int, req AdminRequest) error {
	hash := ""
	if req.Password != "" {
		var err error
		if hash, err = hashAdminPassword(req.Password); err != nil {
			return err
		}
	}
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		user, err := restrictedAdmin(tx, id)
		if err != nil {
			return err
		}
		if err := req.normalize(tx); err != nil {
			return err
		}
		if err := requireFreeUsername(tx, req.Username, id); err != nil {
			return err
		}
		user.Username, user.Disabled = req.Username, req.Disabled
		user.Permissions, user.InboundIds = req.Permissions, req.InboundIds
		if hash != "" {
			user.Password = hash
		}
		user.LoginEpoch++
		return tx.Save(user).Error
	})
}

// Delete removes the admin and its balance; its clients keep working and return to the
// main admin, and the recorded transactions stay.
func (s *AdminService) Delete(id int) error {
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		user, err := restrictedAdmin(tx, id)
		if err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&model.ClientOwner{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&model.BillingAccount{}).Error; err != nil {
			return err
		}
		// Its clients move to the main admin, so its shops do too, closed until reviewed.
		if err := tx.Model(&model.ShopBot{}).Where("owner_id = ?", id).Updates(map[string]any{"owner_id": 0, "enabled": false}).Error; err != nil {
			return err
		}
		return tx.Delete(user).Error
	})
}

// AssignClients moves clients to the admin, or to the main admin when id is 0.
func (s *AdminService) AssignClients(id int, emails []string) (missing []string, err error) {
	err = database.GetDB().Transaction(func(tx *gorm.DB) error {
		if id != 0 {
			if _, err := restrictedAdmin(tx, id); err != nil {
				return err
			}
		}
		missing, err = s.clientService.AssignClients(tx, id, emails)
		return err
	})
	return missing, err
}

// ChangePassword returns the new login epoch, so the caller can keep its own session.
func (s *AdminService) ChangePassword(user *model.User, oldPassword, newPassword string) (int64, error) {
	if !crypto.CheckPasswordHash(user.Password, oldPassword) {
		return 0, errors.New("the current password is not correct")
	}
	hash, err := hashAdminPassword(newPassword)
	if err != nil {
		return 0, err
	}
	next := user.LoginEpoch + 1
	result := database.GetDB().Model(&model.User{}).
		Where("id = ? AND login_epoch = ? AND role <> ?", user.Id, user.LoginEpoch, model.UserRoleOwner).
		Updates(map[string]any{"password": hash, "login_epoch": next})
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected != 1 {
		return 0, ErrUserEpochConflict
	}
	return next, nil
}
