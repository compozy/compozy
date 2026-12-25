import { execFile } from "node:child_process";
import { lstat } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

const execute = promisify(execFile);
// A cold Windows PowerShell start loads .NET and is scanned by antivirus; it can exceed 10 s.
const securityScriptTimeoutMs = 60_000;
const protectedDirectories = new Map<string, { identity: string; pending: Promise<void> }>();

/** chmod cannot protect tokens on Windows; new children must inherit a private DACL. */
export async function protectWindowsDirectory(path: string, refresh = false): Promise<void> {
  const metadata = await lstat(path, { bigint: true });
  const identity = `${metadata.dev}:${metadata.ino}:${metadata.birthtimeNs}`;
  let entry = protectedDirectories.get(path);
  if (entry?.identity !== identity || refresh) {
    const pending = setPrivateACL(path).catch(error => {
      if (protectedDirectories.get(path)?.pending === pending) protectedDirectories.delete(path);
      throw error;
    });
    entry = { identity, pending };
    protectedDirectories.set(path, entry);
  }
  await entry.pending;
}

async function setPrivateACL(path: string): Promise<void> {
  const script = [
    "$ErrorActionPreference = 'Stop'",
    "$user = [System.Security.Principal.WindowsIdentity]::GetCurrent().User",
    "$sids = @($user.Value, 'S-1-5-18', 'S-1-5-32-544')",
    // A write reaches each file below the folder, so a folder that is already private stays as it is.
    "$current = [System.IO.Directory]::GetAccessControl($env:COMPOZY_PRIVATE_DIRECTORY)",
    "$rules = @($current.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))",
    "$private = $current.AreAccessRulesProtected -and $rules.Count -eq $sids.Count -and " +
      "$current.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -eq $user.Value",
    "foreach ($rule in $rules) {" +
      "if ($sids -notcontains $rule.IdentityReference.Value -or $rule.AccessControlType -ne 'Allow' " +
      "-or $rule.FileSystemRights -ne 'FullControl' -or $rule.PropagationFlags -ne 'None' " +
      "-or $rule.InheritanceFlags -ne 'ContainerInherit, ObjectInherit') { $private = $false } }",
    "if ($private) { exit 0 }",
    "$acl = [System.Security.AccessControl.DirectorySecurity]::new()",
    "$acl.SetOwner($user)",
    "$acl.SetAccessRuleProtection($true, $false)",
    "foreach ($sid in $sids) {" +
      "$identity = [System.Security.Principal.SecurityIdentifier]::new($sid);" +
      "$rule = [System.Security.AccessControl.FileSystemAccessRule]::new(" +
      "$identity, 'FullControl', 'ContainerInherit, ObjectInherit', 'None', 'Allow');" +
      "$acl.AddAccessRule($rule) }",
    "[System.IO.Directory]::SetAccessControl($env:COMPOZY_PRIVATE_DIRECTORY, $acl)",
  ].join("; ");
  await executeSecurityScript(script, { COMPOZY_PRIVATE_DIRECTORY: path });
}

/** Restrict the kernel pipe object before publishing its discovery file. */
export async function protectWindowsPipe(endpoint: string): Promise<void> {
  const script = [
    "$ErrorActionPreference = 'Stop'",
    "$user = [System.Security.Principal.WindowsIdentity]::GetCurrent().User",
    // .NET Framework requires at least one PipeDirection bit alongside ChangePermissions.
    "$rights = [System.IO.Pipes.PipeAccessRights]::ReadData -bor [System.IO.Pipes.PipeAccessRights]::ChangePermissions",
    "$pipe = [System.IO.Pipes.NamedPipeClientStream]::new('.', $env:COMPOZY_CONTROL_PIPE_NAME, $rights, [System.IO.Pipes.PipeOptions]::None, [System.Security.Principal.TokenImpersonationLevel]::Anonymous, [System.IO.HandleInheritability]::None)",
    "try { $pipe.Connect(5000); " +
      "$acl = [System.IO.Pipes.PipeSecurity]::new(); " +
      "$acl.SetAccessRuleProtection($true, $false); " +
      "$acl.AddAccessRule([System.IO.Pipes.PipeAccessRule]::new($user, 'FullControl', 'Allow')); " +
      "$pipe.SetAccessControl($acl) } finally { $pipe.Dispose() }",
  ].join("; ");
  await executeSecurityScript(script, { COMPOZY_CONTROL_PIPE_NAME: endpoint.slice(9) });
}

async function executeSecurityScript(
  script: string,
  environment: Record<string, string>
): Promise<void> {
  const command = execute(
    join(
      process.env.SystemRoot || "C:\\Windows",
      "System32",
      "WindowsPowerShell",
      "v1.0",
      "powershell.exe"
    ),
    ["-NoProfile", "-NonInteractive", "-Command", script],
    {
      env: { ...process.env, ...environment },
      windowsHide: true,
      timeout: securityScriptTimeoutMs,
      maxBuffer: 64 * 1024,
    }
  );
  // The script is supplied in argv; signal EOF instead of leaving PowerShell waiting on input.
  command.child.stdin?.end();
  await command;
}
