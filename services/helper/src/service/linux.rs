use crate::service::hub::{
    ensure_core_sha256_configured, log_message, release_managed_core_on_shutdown, routes,
};
use crate::service::profile::{self, LinuxProfile};

use anyhow::{bail, Context, Result};
use std::ffi::{OsStr, OsString};
use std::fs;
use std::future::Future;
use std::io::{Error, ErrorKind};
use std::os::unix::fs::{FileTypeExt, MetadataExt, PermissionsExt};
use std::path::Path;
use std::pin::Pin;
use std::process::{Command, Stdio};
use std::task::{Context as TaskContext, Poll};
use std::time::Duration;
use tokio::net::{UnixListener, UnixStream};
use tokio::runtime::Runtime;
use tokio::signal::unix::{signal, SignalKind};
use tokio::time::Sleep;
use tokio_stream::Stream;

const OWNER_UID_ENV: &str = "CLASH_CLI_HELPER_OWNER_UID";
const OWNER_GID_ENV: &str = "CLASH_CLI_HELPER_OWNER_GID";
const SOCKET_MODE: u32 = 0o660;
const ACCEPT_RETRY_DELAY: Duration = Duration::from_secs(1);

#[derive(Debug, PartialEq, Eq)]
enum ServiceCommand {
    Run,
    Install,
    Uninstall,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Owner {
    uid: u32,
    gid: u32,
}

pub fn main() -> Result<()> {
    match service_command(std::env::args_os().skip(1))? {
        ServiceCommand::Run => run_service(),
        ServiceCommand::Install => install_service(),
        ServiceCommand::Uninstall => uninstall_service(),
    }
}

fn service_command(args: impl IntoIterator<Item = OsString>) -> Result<ServiceCommand> {
    let mut args = args.into_iter();
    let command = match args.next().as_deref() {
        None => ServiceCommand::Run,
        Some(value) if value == OsStr::new("install") => ServiceCommand::Install,
        Some(value) if value == OsStr::new("uninstall") => ServiceCommand::Uninstall,
        Some(value) => bail!("unknown helper command: {}", value.to_string_lossy()),
    };
    if args.next().is_some() {
        bail!("helper accepts at most one command");
    }
    Ok(command)
}

pub(super) fn core_owner() -> Result<(u32, u32), Error> {
    let owner = owner_from_env().map_err(Error::other)?;
    Ok((owner.uid, owner.gid))
}

pub(super) fn ensure_owner_socket(address: &str) -> Result<(), Error> {
    let owner = owner_from_env().map_err(Error::other)?;
    #[cfg(feature = "tui")]
    if crate::service::hub::core_socket_session(address, owner.uid).is_none() {
        return Err(Error::other(
            "Core address is outside the TUI core socket namespace",
        ));
    }
    ensure_owner_socket_owned_by(address, owner)
}

#[cfg(not(feature = "tui"))]
fn ensure_owner_socket_owned_by(address: &str, owner: Owner) -> Result<(), Error> {
    let metadata = fs::symlink_metadata(address)?;
    if !metadata.file_type().is_socket() || metadata.uid() != owner.uid {
        return Err(Error::other(
            "Core address is not a socket owned by the Helper owner",
        ));
    }
    Ok(())
}

#[cfg(feature = "tui")]
fn ensure_owner_socket_owned_by(address: &str, owner: Owner) -> Result<(), Error> {
    let metadata = fs::symlink_metadata(address)?;
    if !metadata.file_type().is_socket() {
        return Err(Error::other("Core address is not a socket"));
    }
    if metadata.uid() != owner.uid {
        return Err(Error::other("Core socket is not owned by the Helper owner"));
    }
    if metadata.mode() & 0o777 != 0o600 {
        return Err(Error::other("Core socket mode is not 0600"));
    }
    let directory = Path::new(address)
        .parent()
        .ok_or_else(|| Error::other("Core socket has no parent directory"))?;
    let directory_metadata = fs::symlink_metadata(directory)?;
    if !directory_metadata.is_dir() {
        return Err(Error::other("Core socket parent is not a directory"));
    }
    if directory_metadata.uid() != owner.uid {
        return Err(Error::other(
            "Core socket directory is not owned by the Helper owner",
        ));
    }
    if directory_metadata.mode() & 0o777 != 0o700 {
        return Err(Error::other("Core socket directory mode is not 0700"));
    }
    Ok(())
}

/// linux/capability.h values; libc does not expose the capget/capset ABI.
#[cfg(feature = "tui")]
const CAP_NET_ADMIN: u32 = 12;
#[cfg(feature = "tui")]
const CAP_NET_RAW: u32 = 13;
#[cfg(feature = "tui")]
const LINUX_CAPABILITY_VERSION_3: u32 = 0x2008_0522;

#[cfg(feature = "tui")]
#[repr(C)]
struct CapabilityHeader {
    version: u32,
    pid: i32,
}

#[cfg(feature = "tui")]
#[repr(C)]
#[derive(Clone, Copy)]
struct CapabilityData {
    effective: u32,
    permitted: u32,
    inheritable: u32,
}

#[cfg(feature = "tui")]
pub(super) const CORE_CAPABILITY_MASK: u64 = (1u64 << CAP_NET_ADMIN) | (1u64 << CAP_NET_RAW);

#[cfg(feature = "tui")]
fn capability_data(mask: u64) -> [CapabilityData; 2] {
    [
        CapabilityData {
            effective: mask as u32,
            permitted: mask as u32,
            inheritable: mask as u32,
        },
        CapabilityData {
            effective: (mask >> 32) as u32,
            permitted: (mask >> 32) as u32,
            inheritable: (mask >> 32) as u32,
        },
    ]
}

/// Runs in the forked child before exec, so it only makes async-signal-safe
/// libc calls and reports the first failure instead of falling back to root.
#[cfg(feature = "tui")]
pub(super) fn enter_core_owner(uid: u32, gid: u32) -> std::io::Result<()> {
    // SAFETY: every call operates on this child process and is checked before
    // the next one; the ABI version matches the capability data layout.
    unsafe {
        if libc::prctl(libc::PR_SET_KEEPCAPS, 1, 0, 0, 0) != 0 {
            return Err(Error::last_os_error());
        }
        if libc::setgroups(0, std::ptr::null()) != 0 {
            return Err(Error::last_os_error());
        }
        if libc::setresgid(gid, gid, gid) != 0 || libc::setresuid(uid, uid, uid) != 0 {
            return Err(Error::last_os_error());
        }
        let mut header = CapabilityHeader {
            version: LINUX_CAPABILITY_VERSION_3,
            pid: 0,
        };
        let data = capability_data(CORE_CAPABILITY_MASK);
        if libc::syscall(
            libc::SYS_capset,
            &mut header as *mut CapabilityHeader,
            data.as_ptr(),
        ) != 0
        {
            return Err(Error::last_os_error());
        }
        for capability in [CAP_NET_ADMIN, CAP_NET_RAW] {
            if libc::prctl(
                libc::PR_CAP_AMBIENT,
                libc::PR_CAP_AMBIENT_RAISE as libc::c_ulong,
                capability as libc::c_ulong,
                0,
                0,
            ) != 0
            {
                return Err(Error::last_os_error());
            }
        }
        // PR_SET_PDEATHSIG is thread-scoped, and this launch runs on a tokio
        // blocking worker that the runtime retires while the core must live.
        // The unit's KillMode=control-group owns cleanup instead.
    }
    Ok(())
}

fn owner_from_env() -> Result<Owner> {
    Ok(Owner {
        uid: read_id_env(OWNER_UID_ENV)?,
        gid: read_id_env(OWNER_GID_ENV)?,
    })
}

fn read_id_env(name: &str) -> Result<u32> {
    let value = std::env::var(name).with_context(|| format!("{name} is not set"))?;
    parse_owner_id(&value).with_context(|| format!("{name} is not a usable ID"))
}

/// Root owns the Core already; an owner of 0 would mean the service is running
/// for nobody and would hand the Core the credentials it is trying to avoid.
fn parse_owner_id(value: &str) -> Result<u32> {
    let id: u32 = value.trim().parse().context("expected an unsigned ID")?;
    if id == 0 {
        bail!("expected a non-root ID");
    }
    Ok(id)
}

/// pkexec and sudo both name the user who asked for the elevation; without one
/// there is nobody to grant the socket to, so installation has no owner.
fn invoking_owner() -> Result<Owner> {
    let uid = ["PKEXEC_UID", "SUDO_UID"]
        .into_iter()
        .find_map(|name| std::env::var(name).ok())
        .context("neither PKEXEC_UID nor SUDO_UID is set; run the installer through pkexec")?;
    let uid = parse_owner_id(&uid).context("the invoking user ID is not usable")?;
    let gid = parse_owner_id(&invoking_gid(uid)?).context("the invoking group is not usable")?;
    Ok(Owner { uid, gid })
}

fn invoking_gid(uid: u32) -> Result<String> {
    let output = Command::new("id")
        .args(["-g", &uid.to_string()])
        .output()
        .context("query the invoking user")?;
    if !output.status.success() {
        bail!("id -g {uid} failed with {}", output.status);
    }
    let value = String::from_utf8(output.stdout)
        .context("id returned invalid UTF-8")?
        .trim()
        .to_string();
    if value.is_empty() {
        bail!("id -g {uid} returned nothing");
    }
    Ok(value)
}

/// systemd splits `ExecStart=` on whitespace and expands `%` specifiers, so the
/// path travels double-quoted with its quotes, backslashes and `%` escaped.
fn quoted_unit_argument(path: &Path) -> String {
    let mut quoted = String::from("\"");
    for character in path.to_string_lossy().chars() {
        match character {
            '"' | '\\' => {
                quoted.push('\\');
                quoted.push(character);
            }
            '%' => quoted.push_str("%%"),
            _ => quoted.push(character),
        }
    }
    quoted.push('"');
    quoted
}

fn unit_contents(executable: &Path, owner: Owner, profile: &LinuxProfile) -> String {
    let mut unit = format!(
        "[Unit]\n\
         Description={description}\n\
         After=nftables.service iptables.service\n\
         StartLimitIntervalSec=60\n\
         StartLimitBurst=5\n\
         \n\
         [Service]\n\
         Type=simple\n\
         ExecStart={executable}\n\
         Group={gid}\n\
         Environment={OWNER_UID_ENV}={uid}\n\
         Environment={OWNER_GID_ENV}={gid}\n\
         RuntimeDirectory={runtime_directory}\n\
         RuntimeDirectoryMode=0755\n\
         Restart=on-failure\n\
         RestartSec=5\n",
        executable = quoted_unit_argument(executable),
        uid = owner.uid,
        gid = owner.gid,
        runtime_directory = profile.runtime_dir_name,
        description = profile.description,
    );
    if profile.harden_service {
        unit.push_str(
            "CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_KILL CAP_NET_ADMIN CAP_NET_RAW CAP_DAC_READ_SEARCH\n\
             KillMode=control-group\n\
             TimeoutStopSec=10\n\
             PrivateTmp=yes\n\
             ProtectSystem=full\n\
             ProtectHome=no\n\
             ProtectControlGroups=yes\n\
             RestrictSUIDSGID=yes\n\
             LockPersonality=yes\n",
        );
    }
    unit.push_str("\n[Install]\nWantedBy=multi-user.target\n");
    unit
}

/// The unit runs this binary as root at every boot, so one the invoking user
/// could overwrite would turn a single polkit approval into standing root.
fn ensure_root_owned(executable: &Path) -> Result<()> {
    let directory = executable
        .parent()
        .context("helper executable has no parent directory")?;
    for path in [executable, directory] {
        let metadata = fs::metadata(path).with_context(|| format!("inspect {}", path.display()))?;
        if metadata.uid() != 0 || metadata.mode() & 0o022 != 0 {
            bail!(
                "{} must be owned by root and not writable by group or others to run as a service; \
                 install the package instead of running an unpacked bundle",
                path.display()
            );
        }
    }
    Ok(())
}

fn installed_owner_uid(unit: &str) -> Option<u32> {
    let prefix = format!("Environment={OWNER_UID_ENV}=");
    unit.lines()
        .find_map(|line| line.strip_prefix(prefix.as_str()))
        .and_then(|value| value.trim().parse().ok())
}

fn ensure_unit_is_free_for(unit_path: &Path, owner: Owner, profile: &LinuxProfile) -> Result<()> {
    let existing = match fs::read_to_string(unit_path) {
        Ok(contents) => contents,
        Err(error) if error.kind() == ErrorKind::NotFound => return Ok(()),
        Err(error) => return Err(error).with_context(|| format!("read {}", unit_path.display())),
    };
    match installed_owner_uid(&existing) {
        Some(uid) if uid != owner.uid => bail!(
            "the Helper is already installed for UID {uid}; \
             run `{} uninstall` as that user first",
            profile.service_name
        ),
        _ => Ok(()),
    }
}

fn install_service() -> Result<()> {
    let executable = std::env::current_exe().context("resolve helper executable path")?;
    ensure_root_owned(&executable)?;
    let owner = invoking_owner()?;
    let profile = profile::ACTIVE;
    ensure_unit_is_free_for(Path::new(profile.unit_path), owner, profile)?;

    fs::write(
        profile.unit_path,
        unit_contents(&executable, owner, profile),
    )
    .with_context(|| format!("write {}", profile.unit_path))?;
    fs::set_permissions(profile.unit_path, fs::Permissions::from_mode(0o644))
        .with_context(|| format!("secure {}", profile.unit_path))?;

    run_systemctl(&["daemon-reload"])?;
    run_systemctl(&["enable", profile.service_name])?;
    run_systemctl(&["restart", profile.service_name])
}

fn uninstall_service() -> Result<()> {
    let profile = profile::ACTIVE;
    silence_systemctl(&["disable", "--now", profile.service_name]);
    match fs::remove_file(profile.unit_path) {
        Ok(()) => {}
        Err(error) if error.kind() == ErrorKind::NotFound => return Ok(()),
        Err(error) => return Err(error).with_context(|| format!("remove {}", profile.unit_path)),
    }
    run_systemctl(&["daemon-reload"])
}

/// A package removal runs this twice, so the second `disable` reporting a unit
/// that is already gone is expected rather than something to print.
fn silence_systemctl(arguments: &[&str]) {
    let _ = Command::new("systemctl")
        .args(arguments)
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status();
}

fn run_systemctl(arguments: &[&str]) -> Result<()> {
    let status = Command::new("systemctl")
        .args(arguments)
        .status()
        .with_context(|| format!("run systemctl {}", arguments.join(" ")))?;
    if !status.success() {
        bail!("systemctl {} failed with {status}", arguments.join(" "));
    }
    Ok(())
}

fn run_service() -> Result<()> {
    ensure_core_sha256_configured()?;
    let owner = owner_from_env()?;
    let profile = profile::ACTIVE;
    let runtime = Runtime::new().context("create helper runtime")?;
    runtime.block_on(async move {
        let mut terminate = signal(SignalKind::terminate()).context("listen for SIGTERM")?;
        let mut interrupt = signal(SignalKind::interrupt()).context("listen for SIGINT")?;
        let shutdown = async move {
            tokio::select! {
                _ = terminate.recv() => {}
                _ = interrupt.recv() => {}
            }
        };
        let incoming = AuthorizedIncoming::bind(owner, profile.socket_path)?;
        warp::serve(routes())
            .serve_incoming_with_graceful_shutdown(incoming, shutdown)
            .await;
        release_managed_core_on_shutdown();
        Ok(())
    })
}

/// Connections are filtered by peer credential rather than by the socket mode
/// alone: a supplementary group membership is enough to reach a `0660` socket,
/// and only the installing user may drive a Core that runs as root.
struct AuthorizedIncoming {
    listener: UnixListener,
    owner: Owner,
    retry: Option<Pin<Box<Sleep>>>,
}

impl AuthorizedIncoming {
    fn bind(owner: Owner, socket_path: &str) -> Result<Self> {
        if Path::new(socket_path).exists() {
            fs::remove_file(socket_path).with_context(|| format!("remove stale {socket_path}"))?;
        }
        let listener =
            UnixListener::bind(socket_path).with_context(|| format!("bind {socket_path}"))?;
        fs::set_permissions(socket_path, fs::Permissions::from_mode(SOCKET_MODE))
            .with_context(|| format!("secure {socket_path}"))?;
        Ok(Self {
            listener,
            owner,
            retry: None,
        })
    }
}

fn is_authorized_peer(stream: &UnixStream, owner: Owner) -> bool {
    matches!(stream.peer_cred(), Ok(credentials) if credentials.uid() == owner.uid)
}

impl Stream for AuthorizedIncoming {
    type Item = Result<UnixStream, Error>;

    /// hyper ends the whole server on the first accept error it is handed, so
    /// resource exhaustion is logged and retried after a pause instead.
    fn poll_next(
        mut self: Pin<&mut Self>,
        context: &mut TaskContext<'_>,
    ) -> Poll<Option<Self::Item>> {
        loop {
            if let Some(retry) = self.retry.as_mut() {
                match retry.as_mut().poll(context) {
                    Poll::Ready(()) => self.retry = None,
                    Poll::Pending => return Poll::Pending,
                }
            }
            match self.listener.poll_accept(context) {
                Poll::Ready(Ok((stream, _))) => {
                    if is_authorized_peer(&stream, self.owner) {
                        return Poll::Ready(Some(Ok(stream)));
                    }
                }
                Poll::Ready(Err(error)) => {
                    log_message(format!("Helper could not accept a connection: {error}"));
                    self.retry = Some(Box::pin(tokio::time::sleep(ACCEPT_RETRY_DELAY)));
                }
                Poll::Pending => return Poll::Pending,
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_service_commands() {
        assert_eq!(service_command([]).unwrap(), ServiceCommand::Run);
        assert_eq!(
            service_command([OsString::from("install")]).unwrap(),
            ServiceCommand::Install
        );
        assert_eq!(
            service_command([OsString::from("uninstall")]).unwrap(),
            ServiceCommand::Uninstall
        );
    }

    #[test]
    fn rejects_unknown_or_extra_service_commands() {
        assert!(service_command([OsString::from("unknown")]).is_err());
        assert!(service_command([OsString::from("install"), OsString::from("extra")]).is_err());
    }

    #[test]
    fn rejects_owner_ids_that_cannot_own_a_core() {
        assert_eq!(parse_owner_id(" 1000\n").unwrap(), 1000);
        assert!(parse_owner_id("0").is_err());
        assert!(parse_owner_id("-1").is_err());
        assert!(parse_owner_id("nobody").is_err());
    }

    #[test]
    fn unit_names_the_owner_and_the_helper_it_starts() {
        let unit = unit_contents(
            Path::new("/opt/FlClash/FlClashHelperService"),
            Owner {
                uid: 1000,
                gid: 1001,
            },
            &profile::FLUTTER_LINUX,
        );

        assert!(unit.contains("ExecStart=\"/opt/FlClash/FlClashHelperService\"\n"));
        assert!(unit.contains("Group=1001\n"));
        assert!(unit.contains("Environment=CLASH_CLI_HELPER_OWNER_UID=1000\n"));
        assert!(unit.contains("Environment=CLASH_CLI_HELPER_OWNER_GID=1001\n"));
        assert!(unit.contains("RuntimeDirectory=flclash\n"));
        assert!(unit.contains("Restart=on-failure\n"));
        assert!(unit.contains("StartLimitBurst=5\n"));
        assert!(!unit.contains("network-online.target"));
        assert!(!unit.contains("CapabilityBoundingSet"));
        assert!(!unit.contains("KillMode"));
        assert!(!unit.contains("ProtectSystem"));
    }

    #[test]
    fn tui_unit_hardens_the_helper_and_its_core() {
        let unit = unit_contents(
            Path::new("/opt/clash-cli/clash-cli-helper"),
            Owner {
                uid: 1000,
                gid: 1001,
            },
            &profile::TUI_LINUX,
        );

        assert!(unit.contains("RuntimeDirectory=clash-cli\n"));
        assert!(unit.contains(
            "CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_KILL CAP_NET_ADMIN CAP_NET_RAW \
             CAP_DAC_READ_SEARCH\n"
        ));
        assert!(unit.contains("KillMode=control-group\n"));
        assert!(unit.contains("TimeoutStopSec=10\n"));
        assert!(unit.contains("PrivateTmp=yes\n"));
        assert!(unit.contains("ProtectSystem=full\n"));
        assert!(unit.contains("ProtectHome=no\n"));
        assert!(unit.contains("ProtectControlGroups=yes\n"));
        assert!(unit.contains("RestrictSUIDSGID=yes\n"));
        assert!(unit.contains("LockPersonality=yes\n"));
        assert!(!unit.contains("RestrictAddressFamilies"));
        assert!(!unit.contains("NoNewPrivileges"));
    }

    #[test]
    fn unit_argument_survives_whitespace_and_specifiers() {
        assert_eq!(
            quoted_unit_argument(Path::new("/home/u/My Apps/100%/a\"b\\c")),
            r#""/home/u/My Apps/100%%/a\"b\\c""#
        );
    }

    #[test]
    fn reads_the_owner_back_out_of_an_installed_unit() {
        let unit = unit_contents(
            Path::new("/opt/FlClash/FlClashHelperService"),
            Owner {
                uid: 1000,
                gid: 1001,
            },
            &profile::FLUTTER_LINUX,
        );

        assert_eq!(installed_owner_uid(&unit), Some(1000));
        assert_eq!(installed_owner_uid("[Unit]\n"), None);
    }

    #[cfg(feature = "tui")]
    fn owner_of(path: &Path) -> Owner {
        let metadata = fs::metadata(path).unwrap();
        Owner {
            uid: metadata.uid(),
            gid: metadata.gid(),
        }
    }

    #[cfg(feature = "tui")]
    struct TempSocket {
        directory: std::path::PathBuf,
        path: std::path::PathBuf,
    }

    #[cfg(feature = "tui")]
    impl TempSocket {
        fn new(name: &str) -> Self {
            let directory = std::env::temp_dir()
                .join(format!("clash-cli-helper-{name}-{}", std::process::id()));
            let _ = fs::remove_dir_all(&directory);
            fs::create_dir(&directory).unwrap();
            fs::set_permissions(&directory, fs::Permissions::from_mode(0o700)).unwrap();
            let path = directory.join("core.sock");
            let _listener = std::os::unix::net::UnixListener::bind(&path).unwrap();
            fs::set_permissions(&path, fs::Permissions::from_mode(0o600)).unwrap();
            Self { directory, path }
        }
    }

    #[cfg(feature = "tui")]
    impl Drop for TempSocket {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.directory);
        }
    }

    #[cfg(feature = "tui")]
    #[test]
    fn tui_owner_socket_must_be_a_private_socket_of_the_owner() {
        let socket = TempSocket::new("owner-socket");
        let owner = owner_of(&socket.directory);
        let address = socket.path.to_str().unwrap();

        assert!(ensure_owner_socket_owned_by(address, owner).is_ok());
        assert!(ensure_owner_socket_owned_by(
            address,
            Owner {
                uid: owner.uid + 1,
                gid: owner.gid,
            }
        )
        .is_err());

        fs::set_permissions(&socket.path, fs::Permissions::from_mode(0o660)).unwrap();
        assert!(ensure_owner_socket_owned_by(address, owner).is_err());
        fs::set_permissions(&socket.path, fs::Permissions::from_mode(0o600)).unwrap();

        fs::set_permissions(&socket.directory, fs::Permissions::from_mode(0o755)).unwrap();
        assert!(ensure_owner_socket_owned_by(address, owner).is_err());
        fs::set_permissions(&socket.directory, fs::Permissions::from_mode(0o700)).unwrap();
        assert!(ensure_owner_socket_owned_by(address, owner).is_ok());
    }

    #[cfg(feature = "tui")]
    #[test]
    fn tui_owner_socket_rejects_a_regular_file() {
        let socket = TempSocket::new("regular-file");
        let owner = owner_of(&socket.directory);
        fs::remove_file(&socket.path).unwrap();
        fs::write(&socket.path, b"not a socket").unwrap();
        fs::set_permissions(&socket.path, fs::Permissions::from_mode(0o600)).unwrap();

        assert!(ensure_owner_socket_owned_by(socket.path.to_str().unwrap(), owner).is_err());
    }

    #[cfg(feature = "tui")]
    #[test]
    fn the_core_is_confined_to_the_two_network_capabilities() {
        let mask = CORE_CAPABILITY_MASK;

        assert_eq!(mask, (1u64 << CAP_NET_ADMIN) | (1u64 << CAP_NET_RAW));
        assert_eq!(mask, 0x3000);
        let data = capability_data(mask);
        assert_eq!(data[0].effective, 0x3000);
        assert_eq!(data[0].permitted, 0x3000);
        assert_eq!(data[0].inheritable, 0x3000);
        assert_eq!(data[1].effective, 0);
        assert_eq!(data[1].permitted, 0);
        assert_eq!(data[1].inheritable, 0);
    }
}
