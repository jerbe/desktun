package secure

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const trustedInstallerSID = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func Owner() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

func UserOnly(path string) error {
	owner, err := Owner()
	if err != nil {
		return err
	}
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + owner + ")(A;;FA;;;SY)(A;;FA;;;BA)")
	if err != nil {
		return err
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	ownerSID, err := windows.StringToSid(owner)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, ownerSID, nil, dacl, nil)
}

func CheckToken(path, owner string) error {
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	sid, _, err := descriptor.Owner()
	if err != nil || sid.String() != owner {
		return errors.New("令牌文件所有者不匹配")
	}
	return checkACL(descriptor, owner)
}

func checkACL(descriptor *windows.SECURITY_DESCRIPTOR, extra string) error {
	acl, _, err := descriptor.DACL()
	if err != nil || acl == nil {
		return errors.New("权限描述符缺少受限 ACL")
	}
	for index := uint32(0); index < uint32(acl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err = windows.GetAce(acl, index, &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&0x08 != 0 {
			continue
		}
		if ace.Header.AceType != 0 {
			if ace.Header.AceType == 5 || ace.Header.AceType == 9 {
				return errors.New("不支持的写入权限规则")
			}
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if sid == "S-1-5-18" || sid == "S-1-5-32-544" || sid == extra {
			continue
		}
		const writable = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_WRITE | windows.GENERIC_ALL
		if ace.Mask&writable != 0 {
			return errors.New("安装资源可被普通用户修改，请使用管理员安装包重新安装")
		}
	}
	return nil
}

func CheckInstall(path string) error {
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(programFiles, path)
	if err != nil || relative == ".." || len(relative) > 2 && relative[:3] == "..\\" {
		return fmt.Errorf("安装版权限助手必须位于系统 Program Files 下的受保护目录（%s）。当前路径：%s。请从托盘退出 DeskTun，运行 Setup 安装版后从开始菜单启动；如需免安装，请下载并完整解压 Windows ZIP 免安装版，不要直接运行安装资源中的 EXE", filepath.Join(programFiles, "DeskTun"), path)
	}
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("安装路径不能包含符号链接")
		}
		descriptor, err := windows.GetNamedSecurityInfo(current, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		if err = checkACL(descriptor, trustedInstallerSID); err != nil {
			return err
		}
		if err = checkOwner(descriptor); err != nil {
			return err
		}
		if filepath.Clean(current) == filepath.Clean(programFiles) {
			break
		}
		if filepath.Dir(current) == current {
			return errors.New("安装目录无效")
		}
	}
	return nil
}

func checkOwner(descriptor *windows.SECURITY_DESCRIPTOR) error {
	owner, _, err := descriptor.Owner()
	if err != nil {
		return err
	}
	sid := owner.String()
	if sid != "S-1-5-18" && sid != "S-1-5-32-544" && sid != trustedInstallerSID {
		return errors.New("安装文件或目录不属于受信任的系统管理员")
	}
	return nil
}

func StateDirectory() (string, error) {
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", err
	}
	path := filepath.Join(programData, "DeskTun")
	if err := ensureStateDirectory(path); err != nil {
		return "", fmt.Errorf("助手状态目录安全初始化失败（%s）：%w", path, err)
	}
	return path, nil
}

func stateDirectorySecurity(path string) (*windows.SECURITY_DESCRIPTOR, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	attributes, err := windows.GetFileAttributes(name)
	if err != nil {
		return nil, err
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil, errors.New("助手状态路径必须是普通目录，不能是重解析点")
	}
	existing, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, err
	}
	if err = checkOwner(existing); err != nil {
		return nil, err
	}
	return existing, nil
}

func ensureStateDirectory(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	descriptor, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	attributes := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor}
	createError := windows.CreateDirectory(name, &attributes)
	if createError != nil && !errors.Is(createError, windows.ERROR_ALREADY_EXISTS) {
		return createError
	}
	existing, err := stateDirectorySecurity(path)
	if err != nil {
		return err
	}
	if err = checkACL(existing, ""); err != nil {
		if createError == nil {
			return err
		}
		if removeError := windows.RemoveDirectory(name); removeError != nil {
			return fmt.Errorf("既有目录权限不安全，且无法作为空目录安全重建；保留全部恢复记录，不删除已有文件：%w", removeError)
		}
		if err = windows.CreateDirectory(name, &attributes); err != nil {
			return err
		}
		existing, err = stateDirectorySecurity(path)
		if err != nil {
			return err
		}
		if err = checkACL(existing, ""); err != nil {
			return err
		}
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}
