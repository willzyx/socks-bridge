UPDATE `ServiceInstall` SET `Description`='Даёт владельцу ключа выходить в интернет через этот компьютер. Удаляется через «Приложения».' WHERE `ServiceInstall`='Service';

UPDATE `LaunchCondition` SET `Description`='На компьютере уже стоит более новая версия Socks Bridge.' WHERE `Condition`='NOT WIX_DOWNGRADE_DETECTED';

-- The service's own SID (ConfigType 5): it opens the key folder to this service only, not to every LocalService service.
CREATE TABLE `MsiServiceConfig` (`MsiServiceConfig` CHAR(72) NOT NULL, `Name` CHAR(255) NOT NULL, `Event` SHORT NOT NULL, `ConfigType` LONG NOT NULL, `Argument` LONGCHAR, `Component_` CHAR(72) NOT NULL PRIMARY KEY `MsiServiceConfig`);
INSERT INTO `MsiServiceConfig` (`MsiServiceConfig`, `Name`, `Event`, `ConfigType`, `Argument`, `Component_`) VALUES ('Sid', 'SocksBridge', 1, 5, '1', 'Program');
INSERT INTO `InstallExecuteSequence` (`Action`, `Condition`, `Sequence`) VALUES ('MsiConfigureServices', 'VersionNT', 5850);

-- Restart after a failure. The MsiServiceConfigFailureActions table does not work for this: with it Windows reports error 1939.
INSERT INTO `CustomAction` (`Action`, `Type`, `Source`, `Target`) VALUES ('Recovery', 3090, 'Exe', 'recovery');
INSERT INTO `InstallExecuteSequence` (`Action`, `Condition`, `Sequence`) VALUES ('Recovery', 'NOT (REMOVE="ALL")', 5860);

-- SY system, BA administrators, S-1-5-80-... the SocksBridge service (sc showsid SocksBridge), BU all users.
CREATE TABLE `MsiLockPermissionsEx` (`MsiLockPermissionsEx` CHAR(72) NOT NULL, `LockObject` CHAR(72) NOT NULL, `Table` CHAR(32) NOT NULL, `SDDLText` LONGCHAR NOT NULL, `Condition` CHAR(255) PRIMARY KEY `MsiLockPermissionsEx`);
INSERT INTO `MsiLockPermissionsEx` (`MsiLockPermissionsEx`, `LockObject`, `Table`, `SDDLText`) VALUES ('Data', 'DATA', 'CreateFolder', 'O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;S-1-5-80-954380443-1265400136-1497863320-687411575-4253171522)(A;OICI;FRFX;;;BU)');
INSERT INTO `MsiLockPermissionsEx` (`MsiLockPermissionsEx`, `LockObject`, `Table`, `SDDLText`) VALUES ('Private', 'PRIVATE', 'CreateFolder', 'O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;S-1-5-80-954380443-1265400136-1497863320-687411575-4253171522)');

-- Close the program's window and tray icon before the check for files in use, otherwise Windows will ask for a reboot.
INSERT INTO `CustomAction` (`Action`, `Type`, `Source`, `Target`) VALUES ('Quit', 98, 'APP', '"[APP]socks-bridge.exe" quit');
INSERT INTO `InstallExecuteSequence` (`Action`, `Condition`, `Sequence`) VALUES ('Quit', 'Installed OR WIX_UPGRADE_DETECTED', 1390);

-- On removal, but not on upgrade, erase the address and data. The service is already stopped by then.
-- If erasing fails, the program is still removed.
INSERT INTO `CustomAction` (`Action`, `Type`, `Source`, `Target`) VALUES ('Cleanup', 3154, 'Exe', 'cleanup');
INSERT INTO `InstallExecuteSequence` (`Action`, `Condition`, `Sequence`) VALUES ('Cleanup', 'REMOVE="ALL" AND NOT UPGRADINGPRODUCTCODE', 2100);

-- The same when a new install is cancelled or fails after the service has already created the address.
-- Rolling back an upgrade must keep the address. Rollback runs in reverse order, hence a number between
-- installing the files (4000) and starting the service (5900): the service is already stopped, the program is still there.
INSERT INTO `CustomAction` (`Action`, `Type`, `Source`, `Target`) VALUES ('Undo', 3410, 'Exe', 'cleanup');
INSERT INTO `InstallExecuteSequence` (`Action`, `Condition`, `Sequence`) VALUES ('Undo', 'NOT Installed AND NOT WIX_UPGRADE_DETECTED', 5870);

-- An upgrade installs the new version over the old one and removes the old one last, so a cancelled or failed upgrade
-- leaves the old version working. This relies on the component GUIDs in socks-bridge.wxs never changing.
-- By default the old version is removed first and is not brought back. Removing it right after InstallInitialize is no better:
-- rollback recreates the service without its SID and restart settings, it cannot read its key and the installer hangs.
UPDATE `InstallExecuteSequence` SET `Sequence`=6501 WHERE `Action`='RemoveExistingProducts';
INSERT INTO `InstallExecuteSequence` (`Action`, `Sequence`) VALUES ('InstallExecute', 6500);
-- "a" instead of the default "o": always replace the files. tor.exe, lyrebird.exe and the bridges have no version to compare.
INSERT INTO `Property` (`Property`, `Value`) VALUES ('REINSTALLMODE', 'amus');

-- After an install or upgrade show the window with the address, no longer with administrator rights.
INSERT INTO `CustomAction` (`Action`, `Type`, `Source`, `Target`) VALUES ('Open', 210, 'Exe', 'installed');
INSERT INTO `InstallUISequence` (`Action`, `Condition`, `Sequence`) VALUES ('Open', 'NOT Installed', 1310);
