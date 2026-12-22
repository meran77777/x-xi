package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

var ErrClientNotOwned = errors.New("this client is not available to your account")

func ownedClients(tx *gorm.DB, idColumn string, userID int) *gorm.DB {
	if userID == 0 {
		return tx
	}
	return tx.Where(idColumn+" IN (SELECT client_id FROM client_owners WHERE user_id = ?)", userID)
}

// requireOwnedClients runs inside the write's own transaction, so a client created or
// reassigned after the request was checked still cannot be taken over.
func (s *ClientService) requireOwnedClients(tx *gorm.DB, records map[string]*model.ClientRecord) error {
	if s.OwnerUserID == 0 || len(records) == 0 {
		return nil
	}
	ids := make([]int, 0, len(records))
	for _, rec := range records {
		ids = append(ids, rec.Id)
	}
	owned, err := countOwnedClients(tx, s.OwnerUserID, ids)
	if err != nil {
		return err
	}
	if owned != len(ids) {
		return ErrClientNotOwned
	}
	return nil
}

func countOwnedClients(tx *gorm.DB, userID int, ids []int) (int, error) {
	total := 0
	for _, batch := range chunkInts(ids, sqlInChunk) {
		var n int64
		if err := tx.Model(&model.ClientOwner{}).Where("user_id = ? AND client_id IN ?", userID, batch).Count(&n).Error; err != nil {
			return 0, err
		}
		total += int(n)
	}
	return total, nil
}

func (s *ClientService) claimClients(tx *gorm.DB, records []*model.ClientRecord) error {
	if s.OwnerUserID == 0 {
		return nil
	}
	ids := make([]int, 0, len(records))
	for _, rec := range records {
		ids = append(ids, rec.Id)
	}
	return setClientOwner(tx, s.OwnerUserID, ids)
}

func setClientOwner(tx *gorm.DB, userID int, clientIDs []int) error {
	for _, batch := range chunkInts(clientIDs, sqlInChunk) {
		if err := tx.Where("client_id IN ?", batch).Delete(&model.ClientOwner{}).Error; err != nil {
			return err
		}
		if userID == 0 {
			continue
		}
		rows := make([]model.ClientOwner, 0, len(batch))
		for _, id := range batch {
			rows = append(rows, model.ClientOwner{ClientId: id, UserId: userID})
		}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&rows).Error; err != nil {
			return err
		}
	}
	return nil
}

// AssignClients hands clients to a restricted admin, or back to the main admin with
// userID 0, and returns the emails that match no client.
func (s *ClientService) AssignClients(tx *gorm.DB, userID int, emails []string) ([]string, error) {
	missing := []string{}
	ids := make([]int, 0, len(emails))
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var rows []model.ClientRecord
		if err := tx.Select("id", "email").Where("email IN ?", batch).Find(&rows).Error; err != nil {
			return nil, err
		}
		found := make(map[string]struct{}, len(rows))
		for _, row := range rows {
			found[row.Email] = struct{}{}
			ids = append(ids, row.Id)
		}
		for _, email := range batch {
			if _, ok := found[email]; !ok {
				missing = append(missing, email)
			}
		}
	}
	return missing, setClientOwner(tx, userID, ids)
}

// OwnedEmails returns the given emails that belong to userID, in the given order.
func (s *ClientService) OwnedEmails(userID int, emails []string) ([]string, error) {
	owned := make(map[string]struct{}, len(emails))
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var rows []string
		err := database.GetDB().Model(&model.ClientRecord{}).
			Joins("JOIN client_owners co ON co.client_id = clients.id AND co.user_id = ?", userID).
			Where("clients.email IN ?", batch).Pluck("clients.email", &rows).Error
		if err != nil {
			return nil, err
		}
		for _, email := range rows {
			owned[email] = struct{}{}
		}
	}
	out := []string{}
	for _, email := range emails {
		if _, ok := owned[email]; ok {
			out = append(out, email)
		}
	}
	return out, nil
}

// OwnsClient reports whether userID owns every client the condition matches, and that there is one.
func (s *ClientService) OwnsClient(userID int, column string, value any) (bool, error) {
	var ids []int
	if err := database.GetDB().Model(&model.ClientRecord{}).Where(clause.Eq{Column: clause.Column{Name: column}, Value: value}).Pluck("id", &ids).Error; err != nil {
		return false, err
	}
	owned, err := countOwnedClients(database.GetDB(), userID, ids)
	return len(ids) > 0 && owned == len(ids), err
}

func (s *ClientService) ExternalSubscriptionURLs(email string) ([]string, error) {
	urls := []string{}
	err := database.GetDB().Model(&model.ClientExternalLink{}).
		Joins("JOIN clients ON clients.id = client_external_links.client_id").
		Where("clients.email = ? AND client_external_links.kind = ?", email, model.ExternalLinkKindSubscription).
		Pluck("client_external_links.value", &urls).Error
	return urls, err
}

func (s *ClientService) EmailExists(email string) (bool, error) {
	var n int64
	err := database.GetDB().Model(&model.ClientRecord{}).Where("LOWER(email) = LOWER(?)", strings.TrimSpace(email)).Count(&n).Error
	return n > 0, err
}
