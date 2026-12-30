CREATE TABLE `TextStyle` (`TextStyle` CHAR(72) NOT NULL, `FaceName` CHAR(32) NOT NULL, `Size` SHORT NOT NULL, `Color` LONG, `StyleBits` SHORT PRIMARY KEY `TextStyle`);
INSERT INTO `TextStyle` (`TextStyle`, `FaceName`, `Size`) VALUES ('Normal', 'Segoe UI', 9);
INSERT INTO `TextStyle` (`TextStyle`, `FaceName`, `Size`, `Color`) VALUES ('Big', 'Segoe UI', 12, 10040064);
INSERT INTO `Property` (`Property`, `Value`) VALUES ('DefaultUIFont', 'Normal');
INSERT INTO `Property` (`Property`, `Value`) VALUES ('ErrorDialog', 'ErrorDlg');

-- Attributes: 1 visible, 2 modal, 4 can be minimized, 65536 error dialog.
CREATE TABLE `Dialog` (`Dialog` CHAR(72) NOT NULL, `HCentering` SHORT NOT NULL, `VCentering` SHORT NOT NULL, `Width` SHORT NOT NULL, `Height` SHORT NOT NULL, `Attributes` LONG, `Title` CHAR(128) LOCALIZABLE, `Control_First` CHAR(50) NOT NULL, `Control_Default` CHAR(50), `Control_Cancel` CHAR(50) PRIMARY KEY `Dialog`);
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`, `Control_Default`, `Control_Cancel`) VALUES ('ConsentDlg', 50, 50, 350, 256, 7, 'Socks Bridge', 'Go', 'Go', 'Cancel');
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`, `Control_Default`, `Control_Cancel`) VALUES ('UpdateDlg', 50, 50, 300, 100, 7, 'Socks Bridge', 'Go', 'Go', 'Cancel');
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`, `Control_Default`, `Control_Cancel`) VALUES ('RemoveDlg', 50, 50, 300, 100, 7, 'Socks Bridge', 'Cancel', 'Cancel', 'Cancel');
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`, `Control_Default`, `Control_Cancel`) VALUES ('ProgressDlg', 50, 50, 300, 100, 5, 'Socks Bridge', 'Cancel', 'Cancel', 'Cancel');
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`, `Control_Default`, `Control_Cancel`) VALUES ('RemovedDlg', 50, 50, 300, 100, 7, 'Socks Bridge', 'Close', 'Close', 'Close');
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`, `Control_Default`, `Control_Cancel`) VALUES ('FailedDlg', 50, 50, 300, 100, 7, 'Socks Bridge', 'Close', 'Close', 'Close');
INSERT INTO `Dialog` (`Dialog`, `HCentering`, `VCentering`, `Width`, `Height`, `Attributes`, `Title`, `Control_First`) VALUES ('ErrorDlg', 50, 10, 300, 110, 65543, 'Socks Bridge', 'ErrorText');

-- Attributes: 3 visible and enabled, +196608 transparent text without underlines in place of &, +5242880 32x32 icon,
-- +8388608 button with a shield: after it Windows will ask for permission.
CREATE TABLE `Control` (`Dialog_` CHAR(72) NOT NULL, `Control` CHAR(50) NOT NULL, `Type` CHAR(20) NOT NULL, `X` SHORT NOT NULL, `Y` SHORT NOT NULL, `Width` SHORT NOT NULL, `Height` SHORT NOT NULL, `Attributes` LONG, `Property` CHAR(50), `Text` LONGCHAR LOCALIZABLE, `Control_Next` CHAR(50), `Help` CHAR(50) LOCALIZABLE PRIMARY KEY `Dialog_`, `Control`);
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ConsentDlg', 'Icon', 'Icon', 12, 12, 24, 24, 5242883, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ConsentDlg', 'Title', 'Text', 46, 14, 290, 18, 196611, '{\Big}Установить Socks Bridge?');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ConsentDlg', 'Text', 'Text', 46, 38, 290, 178, 196611, 'Эта программа позволит человеку, который её вам прислал, выходить в интернет через этот компьютер. Сайты будут видеть адрес вашего домашнего интернета.

• Подключиться сможет только он: нужен ключ, который есть только у него.
• Ваши файлы, сам компьютер и другие устройства дома ему недоступны.
• Связь идёт через сеть Tor. Программа работает, пока компьютер включён, и запускается вместе с Windows.
• Удалить её можно в любой момент: Параметры → Приложения → Socks Bridge.

Если вы согласны, нажмите «Установить». Windows попросит разрешение, нажмите «Да».');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`, `Control_Next`) VALUES ('ConsentDlg', 'Go', 'PushButton', 196, 228, 78, 18, 8388611, 'Установить', 'Cancel');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`, `Control_Next`) VALUES ('ConsentDlg', 'Cancel', 'PushButton', 280, 228, 58, 18, 3, 'Отмена', 'Go');

INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('UpdateDlg', 'Icon', 'Icon', 12, 12, 24, 24, 5242883, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('UpdateDlg', 'Title', 'Text', 46, 14, 240, 18, 196611, '{\Big}Обновить Socks Bridge?');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('UpdateDlg', 'Text', 'Text', 46, 38, 240, 28, 196611, 'На компьютере стоит более старая версия. Адрес останется прежним.');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`, `Control_Next`) VALUES ('UpdateDlg', 'Go', 'PushButton', 146, 72, 78, 18, 8388611, 'Обновить', 'Cancel');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`, `Control_Next`) VALUES ('UpdateDlg', 'Cancel', 'PushButton', 230, 72, 58, 18, 3, 'Отмена', 'Go');

INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemoveDlg', 'Icon', 'Icon', 12, 12, 24, 24, 5242883, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemoveDlg', 'Title', 'Text', 46, 14, 240, 18, 196611, '{\Big}Socks Bridge уже установлен');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemoveDlg', 'Text', 'Text', 46, 38, 240, 28, 196611, 'Открыть его можно из меню «Пуск». Если удалить программу и поставить снова, адрес будет другим.');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`, `Control_Next`) VALUES ('RemoveDlg', 'Go', 'PushButton', 146, 72, 78, 18, 8388611, 'Удалить', 'Cancel');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`, `Control_Next`) VALUES ('RemoveDlg', 'Cancel', 'PushButton', 230, 72, 58, 18, 3, 'Закрыть', 'Go');

INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ProgressDlg', 'Icon', 'Icon', 12, 12, 24, 24, 5242883, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ProgressDlg', 'Title', 'Text', 46, 14, 240, 18, 196611, '{\Big}Подождите, это меньше минуты');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ProgressDlg', 'Bar', 'ProgressBar', 46, 42, 240, 10, 1, 'Готово');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ProgressDlg', 'Cancel', 'PushButton', 230, 72, 58, 18, 3, 'Отмена');

INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemovedDlg', 'Icon', 'Icon', 12, 12, 24, 24, 5242883, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemovedDlg', 'Title', 'Text', 46, 14, 240, 18, 196611, '{\Big}Программа удалена');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemovedDlg', 'Text', 'Text', 46, 38, 240, 28, 196611, 'Выходить в интернет через этот компьютер больше нельзя.');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('RemovedDlg', 'Close', 'PushButton', 230, 72, 58, 18, 3, 'Закрыть');

INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('FailedDlg', 'Icon', 'Icon', 12, 12, 24, 24, 5242883, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('FailedDlg', 'Title', 'Text', 46, 14, 240, 18, 196611, '{\Big}Не получилось');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('FailedDlg', 'Text', 'Text', 46, 38, 240, 28, 196611, 'На компьютере всё осталось как было. Попробуйте ещё раз или напишите тому, кто прислал вам программу.');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('FailedDlg', 'Close', 'PushButton', 230, 72, 58, 18, 3, 'Закрыть');

-- In the error dialog Windows itself keeps the buttons it needs and positions them.
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'ErrorIcon', 'Icon', 12, 12, 24, 24, 5242881, 'icon');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'ErrorText', 'Text', 46, 14, 240, 58, 131075, 'Ошибка');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'A', 'PushButton', 100, 82, 58, 18, 3, 'Отмена');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'C', 'PushButton', 100, 82, 58, 18, 3, 'Отмена');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'I', 'PushButton', 100, 82, 58, 18, 3, 'Пропустить');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'N', 'PushButton', 100, 82, 58, 18, 3, 'Нет');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'O', 'PushButton', 100, 82, 58, 18, 3, 'ОК');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'R', 'PushButton', 100, 82, 58, 18, 3, 'Повторить');
INSERT INTO `Control` (`Dialog_`, `Control`, `Type`, `X`, `Y`, `Width`, `Height`, `Attributes`, `Text`) VALUES ('ErrorDlg', 'Y', 'PushButton', 100, 82, 58, 18, 3, 'Да');

CREATE TABLE `ControlEvent` (`Dialog_` CHAR(72) NOT NULL, `Control_` CHAR(50) NOT NULL, `Event` CHAR(50) NOT NULL, `Argument` CHAR(255) NOT NULL, `Condition` CHAR(255), `Ordering` SHORT PRIMARY KEY `Dialog_`, `Control_`, `Event`, `Argument`, `Condition`);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ConsentDlg', 'Go', 'EndDialog', 'Return', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ConsentDlg', 'Cancel', 'EndDialog', 'Exit', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('UpdateDlg', 'Go', 'EndDialog', 'Return', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('UpdateDlg', 'Cancel', 'EndDialog', 'Exit', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('RemoveDlg', 'Go', '[REMOVING]', '1', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('RemoveDlg', 'Go', 'Remove', 'ALL', '1', 2);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('RemoveDlg', 'Go', 'EndDialog', 'Return', '1', 3);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('RemoveDlg', 'Cancel', 'EndDialog', 'Exit', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ProgressDlg', 'Cancel', 'EndDialog', 'Exit', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('RemovedDlg', 'Close', 'EndDialog', 'Return', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('FailedDlg', 'Close', 'EndDialog', 'Exit', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'A', 'EndDialog', 'ErrorAbort', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'C', 'EndDialog', 'ErrorCancel', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'I', 'EndDialog', 'ErrorIgnore', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'N', 'EndDialog', 'ErrorNo', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'O', 'EndDialog', 'ErrorOk', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'R', 'EndDialog', 'ErrorRetry', '1', 1);
INSERT INTO `ControlEvent` (`Dialog_`, `Control_`, `Event`, `Argument`, `Condition`, `Ordering`) VALUES ('ErrorDlg', 'Y', 'EndDialog', 'ErrorYes', '1', 1);

CREATE TABLE `EventMapping` (`Dialog_` CHAR(72) NOT NULL, `Control_` CHAR(50) NOT NULL, `Event` CHAR(50) NOT NULL, `Attribute` CHAR(50) NOT NULL PRIMARY KEY `Dialog_`, `Control_`, `Event`);
INSERT INTO `EventMapping` (`Dialog_`, `Control_`, `Event`, `Attribute`) VALUES ('ProgressDlg', 'Bar', 'SetProgress', 'Progress');

INSERT INTO `InstallUISequence` (`Action`, `Condition`, `Sequence`) VALUES ('ConsentDlg', 'NOT Installed AND NOT WIX_UPGRADE_DETECTED', 1210);
INSERT INTO `InstallUISequence` (`Action`, `Condition`, `Sequence`) VALUES ('UpdateDlg', 'NOT Installed AND WIX_UPGRADE_DETECTED', 1220);
INSERT INTO `InstallUISequence` (`Action`, `Condition`, `Sequence`) VALUES ('RemoveDlg', 'Installed', 1230);
INSERT INTO `InstallUISequence` (`Action`, `Sequence`) VALUES ('ProgressDlg', 1280);
INSERT INTO `InstallUISequence` (`Action`, `Condition`, `Sequence`) VALUES ('RemovedDlg', 'REMOVING', -1);
INSERT INTO `InstallUISequence` (`Action`, `Sequence`) VALUES ('FailedDlg', -3);
