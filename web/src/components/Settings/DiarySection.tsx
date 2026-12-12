import { ConnectError } from "@connectrpc/connect";
import { Button, Spinner } from "@usememos/ui";
import { useState } from "react";
import { DiaryPasswordDialog, type DiaryPasswordMode } from "@/components/Diary/DiaryPasswordDialog";
import { useDiaryAction, useDiaryStatus } from "@/hooks/useDiaryQueries";
import { showErrorToast } from "@/lib/toast";
import { useTranslate } from "@/utils/i18n";
import SettingSection from "./SettingSection";

export default function DiarySection() {
  const t = useTranslate();
  const status = useDiaryStatus();
  const [dialog, setDialog] = useState<DiaryPasswordMode>();
  const { mutateAsync, isPending } = useDiaryAction();
  const disable = async () => {
    try {
      await mutateAsync({ type: "disable" });
    } catch (error) {
      showErrorToast(ConnectError.from(error).rawMessage);
    }
  };

  return (
    <SettingSection title={t("setting.diary.label")}>
      {status.isPending ? (
        <Spinner />
      ) : status.isError ? (
        <p role="alert" className="mu-body text-mu-text-secondary">
          {ConnectError.from(status.error).rawMessage}
        </p>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button variant="neutral" onClick={() => setDialog(status.data.enabled ? "change" : "set")}>
            {t(status.data.enabled ? "setting.account.change-password" : "diary.enable")}
          </Button>
          <Button variant="ghost" onClick={() => setDialog("reset")}>
            {t("diary.reset")}
          </Button>
          {status.data.enabled && (
            <Button variant="ghost" onClick={disable} loading={isPending}>
              {t("diary.disable")}
            </Button>
          )}
        </div>
      )}
      {dialog && <DiaryPasswordDialog mode={dialog} onClose={() => setDialog(undefined)} />}
    </SettingSection>
  );
}
