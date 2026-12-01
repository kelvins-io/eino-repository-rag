package service

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/kelvins-io/eino-repository-rag/internal/logger"
	"github.com/kelvins-io/eino-repository-rag/internal/model"
	"github.com/kelvins-io/eino-repository-rag/internal/repository"
)

const (
	defaultTenantCode   = "default"
	tenantAdminUsername = "admin"
	adminPasswordLen    = 16
	passwordAlphabet    = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

	// 登录页预填的访客账号。密码至少 6 位，与注册校验一致。
	guestTenantCode = "guest"
	guestTenantName = "访客"
	guestUsername   = "guest"
	guestPassword   = "guest123"
	guestDisplay    = "访客"
)

// IsPlatformAdmin 是否为 default 租户下的 admin（唯一可创建租户的账号）。
func IsPlatformAdmin(tenantCode, username string) bool {
	return strings.TrimSpace(tenantCode) == defaultTenantCode &&
		strings.TrimSpace(username) == tenantAdminUsername
}

// EnsureGuestLogin 确保租户 guest 下存在可登录的 guest / guest123。
// 账号已存在但密码不同或被禁止登录时，重置为该默认值，保证登录页预填可以直接成功。
func (s *AuthService) EnsureGuestLogin() error {
	tenant, err := s.ensureGuestTenant()
	if err != nil {
		return err
	}
	return s.ensureGuestUser(tenant)
}

func (s *AuthService) ensureGuestTenant() (*model.Tenant, error) {
	t, err := s.tenants.GetByCode(guestTenantCode)
	if err == nil {
		return t, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	t = &model.Tenant{
		Code:           guestTenantCode,
		Name:           guestTenantName,
		MaxFiles:       model.DefaultTenantMaxFiles,
		MaxFileSizeMB:  model.DefaultTenantMaxFileSizeMB,
		MaxSessions:    model.DefaultTenantMaxSessions,
		MaxTurns:       model.DefaultTenantMaxTurns,
		MaxVoiceInputs: model.DefaultTenantMaxVoiceInputs,
		MaxTTS:         model.DefaultTenantMaxTTS,
	}
	if err := s.tenants.Create(t); err != nil {
		if existing, getErr := s.tenants.GetByCode(guestTenantCode); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return t, nil
}

func (s *AuthService) ensureGuestUser(tenant *model.Tenant) error {
	existing, err := s.users.GetByTenantUsername(tenant.ID, guestUsername)
	if err == nil {
		if existing.LoginEnabled && bcrypt.CompareHashAndPassword([]byte(existing.PasswordHash), []byte(guestPassword)) == nil {
			return nil
		}
		hash, err := guestPasswordHash()
		if err != nil {
			return err
		}
		if err := s.users.SetPasswordAndLogin(tenant.ID, guestUsername, hash, true); err != nil {
			return err
		}
		logger.L().Info("访客账号已重置为默认密码",
			zap.String("tenant_code", guestTenantCode),
			zap.String("username", guestUsername),
		)
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	hash, err := guestPasswordHash()
	if err != nil {
		return err
	}
	user := &model.User{
		TenantID:     tenant.ID,
		Username:     guestUsername,
		PasswordHash: hash,
		DisplayName:  guestDisplay,
		LoginEnabled: true,
	}
	if err := s.users.Create(user); err != nil {
		if _, getErr := s.users.GetByTenantUsername(tenant.ID, guestUsername); getErr == nil {
			return s.users.SetPasswordAndLogin(tenant.ID, guestUsername, hash, true)
		}
		return err
	}
	logger.L().Info("访客账号已创建",
		zap.String("tenant_code", guestTenantCode),
		zap.String("username", guestUsername),
	)
	return nil
}

func guestPasswordHash() (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(guestPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// EnsureTenantAdmin 确保租户下存在 admin。已存在则跳过，不重置密码。
func (s *AuthService) EnsureTenantAdmin(tenant *model.Tenant) error {
	if tenant == nil || tenant.ID == 0 {
		return fmt.Errorf("无效租户")
	}
	created, password, err := ensureTenantAdmin(s.users, tenant)
	if err != nil {
		return err
	}
	if created {
		logTenantAdminCreated(tenant, password)
	}
	return nil
}

func ensureTenantAdmin(users *repository.UserRepo, tenant *model.Tenant) (created bool, password string, err error) {
	if _, err = users.GetByTenantUsername(tenant.ID, tenantAdminUsername); err == nil {
		return false, "", nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, "", err
	}

	password, err = randomPassword(adminPasswordLen)
	if err != nil {
		return false, "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return false, "", fmt.Errorf("hash password: %w", err)
	}
	user := &model.User{
		TenantID:     tenant.ID,
		Username:     tenantAdminUsername,
		PasswordHash: string(hash),
		DisplayName:  "管理员",
		LoginEnabled: true,
	}
	if err = users.Create(user); err != nil {
		if _, getErr := users.GetByTenantUsername(tenant.ID, tenantAdminUsername); getErr == nil {
			return false, "", nil
		}
		return false, "", err
	}
	return true, password, nil
}

func randomPassword(n int) (string, error) {
	if n <= 0 {
		return "", fmt.Errorf("invalid password length")
	}
	alphabet := []rune(passwordAlphabet)
	if len(alphabet) == 0 {
		return "", fmt.Errorf("empty password alphabet")
	}
	max := big.NewInt(int64(len(alphabet)))
	out := make([]rune, n)
	for i := 0; i < n; i++ {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = alphabet[v.Int64()]
	}
	return string(out), nil
}

func logTenantAdminCreated(tenant *model.Tenant, password string) {
	logger.L().Info("租户管理员已创建",
		zap.Uint("tenant_id", tenant.ID),
		zap.String("tenant_code", tenant.Code),
		zap.String("username", tenantAdminUsername),
		zap.String("password", password),
	)
}

func newCreateTenantResult(tenant *model.Tenant) *CreateTenantResult {
	return &CreateTenantResult{
		ID:            tenant.ID,
		Code:          tenant.Code,
		Name:          tenant.Name,
		CreatedAt:     tenant.CreatedAt,
		UpdatedAt:     tenant.UpdatedAt,
		AdminUsername: tenantAdminUsername,
	}
}
