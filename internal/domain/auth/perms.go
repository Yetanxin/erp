package auth

import "context"

// Perms 返回该用户通过角色获得的全部功能点码。
//
// 每次请求都查一次数据库（一条小 JOIN），刻意不做进程内缓存：
// 管理员改了角色权限，用户下次点击立即生效，不需要等缓存过期或重启服务。
// 数据量是"权限码几十条"，这条查询代价远小于一次页面渲染。
func (s *Service) Perms(ctx context.Context, userID int64) (map[string]bool, error) {
	return s.repo.PermsByUser(ctx, userID)
}
