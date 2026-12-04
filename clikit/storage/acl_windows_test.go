//go:build windows

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsProtectedDACLAndBroadPermissionDetection(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "secrets.json")

	if err := WritePrivateFile(target, []byte(`{"schemaVersion":1,"data":{"alpha":"enc"}}`+"\n")); err != nil {
		t.Fatalf("WritePrivateFile failed: %v", err)
	}
	h, err := openRegularHandleNoFollow(target, windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		t.Fatalf("openRegularHandleNoFollow failed: %v", err)
	}
	supportsACL := volumeSupportsPersistentACLs(h)
	_ = windows.CloseHandle(h)
	if !supportsACL {
		t.Skip("temporary volume does not support persistent NTFS ACLs")
	}

	if HasBroadPermissions(target) {
		t.Fatal("expected newly created private file not to have broad Windows ACLs")
	}
	if err := RestrictPrivateFile(dir); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("RestrictPrivateFile(dir) err = %v, want os.ErrInvalid", err)
	}

	// 1. 向目标文件注入 BUILTIN\Users 读权限，验证宽权限检测能够精确捕获。
	usersSID, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatalf("CreateWellKnownSid(Users): %v", err)
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(usersSID)
	sd, err := windows.GetNamedSecurityInfo(target, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo: %v", err)
	}
	oldDACL, _, err := sd.DACL()
	if err != nil {
		t.Fatalf("sd.DACL: %v", err)
	}
	broadDACL, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.FILE_GENERIC_READ,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_ALIAS,
			TrusteeValue: windows.TrusteeValueFromSID(usersSID),
		},
	}}, oldDACL)
	if err != nil {
		t.Fatalf("ACLFromEntries: %v", err)
	}
	if err := windows.SetNamedSecurityInfo(
		target,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, broadDACL, nil,
	); err != nil {
		t.Fatalf("SetNamedSecurityInfo(broad): %v", err)
	}
	if !HasBroadPermissions(target) {
		t.Fatal("expected file with BUILTIN\\Users read ACE to report broad permissions")
	}

	// 若当前环境支持创建符号链接，验证重解析点被拒绝且不篡改目标文件 ACL。
	linkPath := filepath.Join(dir, "link-secrets.json")
	if err := os.Symlink(target, linkPath); err == nil {
		if HasBroadPermissions(linkPath) {
			t.Fatal("expected symlink not to report broad Windows ACLs")
		}
		if err := RestrictPrivateFile(linkPath); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("RestrictPrivateFile(symlink) err = %v, want os.ErrInvalid", err)
		}
		if !HasBroadPermissions(target) {
			t.Fatal("RestrictPrivateFile(symlink) must not mutate symlink target ACL")
		}
	}

	// 2. 直接调用 RestrictPrivateFile 必须阻断继承并消除宽权限暴露。
	if err := RestrictPrivateFile(target); err != nil {
		t.Fatalf("RestrictPrivateFile failed: %v", err)
	}
	if HasBroadPermissions(target) {
		t.Fatal("expected HasBroadPermissions=false after RestrictPrivateFile")
	}
	sdAfter, err := windows.GetNamedSecurityInfo(target, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo after restrict: %v", err)
	}
	ctrl, _, err := sdAfter.Control()
	if err != nil {
		t.Fatalf("sd.Control: %v", err)
	}
	if (ctrl & windows.SE_DACL_PROTECTED) == 0 {
		t.Fatal("expected SE_DACL_PROTECTED to be set on restricted file")
	}

	// 3. 模拟从只读介质复制后带有只读属性与宽权限的目标文件，验证原子重写可覆盖并重新收紧 ACL。
	if err := windows.SetNamedSecurityInfo(
		target,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, broadDACL, nil,
	); err != nil {
		t.Fatalf("SetNamedSecurityInfo(re-broad): %v", err)
	}
	if err := os.Chmod(target, 0o400); err != nil {
		t.Fatalf("Chmod readonly: %v", err)
	}
	if err := WritePrivateFile(target, []byte(`{"schemaVersion":1,"data":{"alpha":"enc2"}}`+"\n")); err != nil {
		t.Fatalf("WritePrivateFile over readonly target failed: %v", err)
	}
	if HasBroadPermissions(target) {
		t.Fatal("expected re-saved private file ACL to be tightened back to trusted SIDs only")
	}
}

func TestWindowsRestrictPrivateDirAndNoIndex(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	if err := RestrictPrivateDir(dataDir); err != nil {
		t.Fatalf("RestrictPrivateDir: %v", err)
	}
	// 第二次调用应命中幂等快速路径。
	if err := RestrictPrivateDir(dataDir); err != nil {
		t.Fatalf("second RestrictPrivateDir: %v", err)
	}

	// RestrictPrivateDir 与 MarkDataDirNoIndex 保持职责解耦，需显式标记免索引。
	p, err := windows.UTF16PtrFromString(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkDataDirNoIndex(dataDir); err != nil {
		t.Fatalf("MarkDataDirNoIndex: %v", err)
	}
	if err := MarkDataDirNoIndex(dataDir); err != nil {
		t.Fatalf("second MarkDataDirNoIndex: %v", err)
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		t.Fatalf("GetFileAttributes: %v", err)
	}
	if attrs&windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED == 0 {
		t.Fatalf("expected FILE_ATTRIBUTE_NOT_CONTENT_INDEXED on %s, attrs=%#x", dataDir, attrs)
	}

	h, err := openRegularDirHandleNoFollow(dataDir, windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL)
	if err != nil {
		t.Fatalf("openRegularDirHandleNoFollow: %v", err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if volumeSupportsPersistentACLs(h) {
		trusted, err := trustedPrivateSIDs()
		if err != nil {
			t.Fatalf("trustedPrivateSIDs: %v", err)
		}
		if !isPrivateProtectedDir(h, trusted) {
			t.Fatal("expected RestrictPrivateDir directory to satisfy isPrivateProtectedDir")
		}
		if HasBroadDirPermissions(dataDir) {
			t.Fatal("expected RestrictPrivateDir directory not to report broad permissions")
		}
		usersSID, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
		if err != nil {
			t.Fatalf("CreateWellKnownSid(Users): %v", err)
		}
		var dirPinner runtime.Pinner
		defer dirPinner.Unpin()
		dirPinner.Pin(usersSID)
		dirSD, err := windows.GetNamedSecurityInfo(dataDir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatalf("GetNamedSecurityInfo(dir): %v", err)
		}
		oldDirDACL, _, err := dirSD.DACL()
		if err != nil {
			t.Fatalf("dirSD.DACL: %v", err)
		}
		broadDirDACL, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
			AccessPermissions: windows.FILE_GENERIC_READ,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.CONTAINER_INHERIT_ACE | windows.OBJECT_INHERIT_ACE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_ALIAS,
				TrusteeValue: windows.TrusteeValueFromSID(usersSID),
			},
		}}, oldDirDACL)
		if err != nil {
			t.Fatalf("ACLFromEntries(dir): %v", err)
		}
		if err := windows.SetNamedSecurityInfo(
			dataDir,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			nil, nil, broadDirDACL, nil,
		); err != nil {
			t.Fatalf("SetNamedSecurityInfo(dir broad): %v", err)
		}
		if !HasBroadDirPermissions(dataDir) {
			t.Fatal("expected directory with BUILTIN\\Users ACE to report broad permissions")
		}
		if err := RestrictPrivateDir(dataDir); err != nil {
			t.Fatalf("RestrictPrivateDir(re-tighten): %v", err)
		}
		if HasBroadDirPermissions(dataDir) {
			t.Fatal("expected re-tightened directory not to report broad permissions")
		}
	}

	filePath := filepath.Join(parent, "plain.txt")
	if err := os.WriteFile(filePath, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestrictPrivateDir(filePath); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("RestrictPrivateDir(file) err = %v, want os.ErrInvalid", err)
	}
	if err := MarkDataDirNoIndex(filePath); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("MarkDataDirNoIndex(file) err = %v, want os.ErrInvalid", err)
	}
	if err := MarkDataDirNoIndex(filepath.Join(parent, "missing-dir")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("MarkDataDirNoIndex(missing) err = %v, want os.ErrNotExist", err)
	}
	dirLink := filepath.Join(parent, "dir-link")
	if err := os.Symlink(dataDir, dirLink); err == nil {
		if err := RestrictPrivateDir(dirLink); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("RestrictPrivateDir(symlink) err = %v, want os.ErrInvalid", err)
		}
		if err := MarkDataDirNoIndex(dirLink); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("MarkDataDirNoIndex(symlink) err = %v, want os.ErrInvalid", err)
		}
	}
}
