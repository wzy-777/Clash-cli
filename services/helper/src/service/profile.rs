/// One helper deployment. The Flutter package and the TUI package install
/// side by side, so every service name, path and protocol version is part of a
/// separate contract; a build activates exactly one of them.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct LinuxProfile {
    pub service_name: &'static str,
    pub unit_path: &'static str,
    pub runtime_dir_name: &'static str,
    pub socket_path: &'static str,
    pub protocol_version: &'static str,
    pub core_name: &'static str,
    pub harden_service: bool,
}

#[cfg(any(test, not(all(target_os = "linux", feature = "tui"))))]
pub(crate) const FLUTTER_LINUX: LinuxProfile = LinuxProfile {
    service_name: "flclash-helper",
    unit_path: "/etc/systemd/system/flclash-helper.service",
    runtime_dir_name: "flclash",
    socket_path: "/run/flclash/helper.sock",
    protocol_version: "6",
    core_name: env!("CORE_NAME"),
    harden_service: false,
};

#[cfg(any(test, all(target_os = "linux", feature = "tui")))]
pub(crate) const TUI_LINUX: LinuxProfile = LinuxProfile {
    service_name: "flclash-tui-helper",
    unit_path: "/etc/systemd/system/flclash-tui-helper.service",
    runtime_dir_name: "flclash-tui",
    socket_path: "/run/flclash-tui/helper.sock",
    protocol_version: "7",
    core_name: "flclash-tui-core",
    harden_service: true,
};

#[cfg(all(target_os = "linux", feature = "tui"))]
pub(crate) const ACTIVE: &LinuxProfile = &TUI_LINUX;
#[cfg(not(all(target_os = "linux", feature = "tui")))]
pub(crate) const ACTIVE: &LinuxProfile = &FLUTTER_LINUX;

#[cfg(all(target_os = "linux", feature = "tui"))]
pub(crate) const CORE_NAME: &str = TUI_LINUX.core_name;
#[cfg(not(all(target_os = "linux", feature = "tui")))]
pub(crate) const CORE_NAME: &str = FLUTTER_LINUX.core_name;

#[cfg(windows)]
pub(crate) const PROTOCOL_VERSION: &str = "8";
#[cfg(all(not(windows), target_os = "linux", feature = "tui"))]
pub(crate) const PROTOCOL_VERSION: &str = "7";
#[cfg(all(not(windows), not(all(target_os = "linux", feature = "tui"))))]
pub(crate) const PROTOCOL_VERSION: &str = "6";

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn keeps_the_flutter_names() {
        assert_eq!(FLUTTER_LINUX.service_name, "flclash-helper");
        assert_eq!(
            FLUTTER_LINUX.unit_path,
            "/etc/systemd/system/flclash-helper.service"
        );
        assert_eq!(FLUTTER_LINUX.runtime_dir_name, "flclash");
        assert_eq!(FLUTTER_LINUX.socket_path, "/run/flclash/helper.sock");
        assert_eq!(FLUTTER_LINUX.protocol_version, "6");
        assert!(!FLUTTER_LINUX.harden_service);
    }

    #[test]
    fn uses_the_tui_names_and_paths() {
        assert_eq!(TUI_LINUX.service_name, "flclash-tui-helper");
        assert_eq!(
            TUI_LINUX.unit_path,
            "/etc/systemd/system/flclash-tui-helper.service"
        );
        assert_eq!(TUI_LINUX.runtime_dir_name, "flclash-tui");
        assert_eq!(TUI_LINUX.socket_path, "/run/flclash-tui/helper.sock");
        assert_eq!(TUI_LINUX.protocol_version, "7");
        assert_eq!(TUI_LINUX.core_name, "flclash-tui-core");
        assert!(TUI_LINUX.harden_service);
    }

    #[test]
    fn activates_the_profile_the_build_asks_for() {
        if cfg!(all(target_os = "linux", feature = "tui")) {
            assert_eq!(ACTIVE, &TUI_LINUX);
        } else {
            assert_eq!(ACTIVE, &FLUTTER_LINUX);
        }
        assert_eq!(CORE_NAME, ACTIVE.core_name);
    }

    #[test]
    fn speaks_version_seven_only_for_the_linux_tui() {
        if cfg!(windows) {
            assert_eq!(PROTOCOL_VERSION, "8");
        } else {
            assert_eq!(PROTOCOL_VERSION, ACTIVE.protocol_version);
            let expected = if cfg!(all(target_os = "linux", feature = "tui")) {
                "7"
            } else {
                "6"
            };
            assert_eq!(PROTOCOL_VERSION, expected);
        }
    }
}
