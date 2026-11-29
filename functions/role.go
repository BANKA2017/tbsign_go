package _function

const (
	RoleDeleted = "deleted"
	RoleBanned  = "banned"
	RoleUser    = "user"
	RoleVIP     = "vip"
	RoleAdmin   = "admin"
	RoleGuest   = "guest"
	RoleBot     = "bot"
)

const GuestUID = "0"
const OwnerUID = "1"

var NormalRoleList = []string{RoleUser, RoleVIP, RoleAdmin}
