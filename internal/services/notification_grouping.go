package services

import (
	"context"

	"gorm.io/gorm"
	"mride-backend/internal/models"
)

func (n *NotificationSvc) GetGroupedNotifications(ctx context.Context, userID uint, limit, offset int) (*models.NotificationsResp, error) {
	if limit <= 0 {
		limit = 20
	}
	db := n.db.WithContext(ctx)
	items, err := groupedNotificationPage(db, userID, limit, max(offset, 0))
	if err != nil {
		return nil, err
	}
	var count int64
	err = db.Model(&models.Notification{}).Where("user_id = ? AND read = ?", userID, false).Count(&count).Error
	if err != nil {
		return nil, err
	}
	return &models.NotificationsResp{Notifications: items, UnreadCount: int(count)}, nil
}

func groupedNotificationPage(db *gorm.DB, userID uint, limit, offset int) ([]models.NotificationListItem, error) {
	query := db.Model(&models.Notification{}).Where("user_id = ?", userID).
		Order("created_at DESC NULLS LAST, id DESC")
	rows, err := query.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]models.NotificationListItem, 0)
	position := -1
	previousLink := ""
	for rows.Next() {
		var row models.Notification
		if err := query.ScanRows(rows, &row); err != nil {
			return nil, err
		}
		item := notificationListItem(row)
		link := ""
		if row.Type == "chat_message" && !row.Read {
			link = item.DeepLink
		}
		if link != "" && link == previousLink {
			if position >= offset {
				group := &items[len(items)-1]
				if len(group.GroupedIDs) == 0 {
					group.GroupedIDs = append(group.GroupedIDs, group.ID)
				}
				group.GroupedIDs = append(group.GroupedIDs, row.ID)
			}
			continue
		}
		position++
		previousLink = link
		if position < offset {
			continue
		}
		if len(items) == limit {
			break
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
