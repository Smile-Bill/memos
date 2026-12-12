import { Code, ConnectError } from "@connectrpc/connect";
import { Button, Dialog, Field, Input } from "@usememos/ui";
import { type FormEvent, useState } from "react";
import { useDiaryAction } from "@/hooks/useDiaryQueries";
import { useFieldErrors } from "@/hooks/useFieldErrors";
import { showErrorToast } from "@/lib/toast";
import { useTranslate } from "@/utils/i18n";

export type DiaryPasswordMode = "unlock" | "set" | "change" | "reset";

interface DiaryPasswordDialogProps {
  mode: DiaryPasswordMode;
  onClose: () => void;
}

export function DiaryPasswordDialog({ mode, onClose }: DiaryPasswordDialogProps) {
  const t = useTranslate();
  const { mutateAsync, isPending } = useDiaryAction();
  const [password, setPassword] = useState("");
  const [credential, setCredential] = useState("");
  const fieldErrors = useFieldErrors<"password" | "credential">();
  const unlock = mode === "unlock";
  const reset = mode === "reset";
  const title = t(
    mode === "unlock"
      ? "diary.unlock"
      : mode === "set"
        ? "diary.enable"
        : mode === "reset"
          ? "diary.reset"
          : "setting.account.change-password",
  );

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!password || ((mode === "change" || reset) && !credential)) {
      fieldErrors.set(!password ? "password" : "credential", t("message.fill-all"));
      return;
    }
    try {
      await mutateAsync(
        unlock
          ? { type: "unlock", password }
          : reset
            ? { type: "reset", password, accountPassword: credential }
            : { type: "set", password, currentPassword: credential },
      );
      onClose();
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.PermissionDenied) {
        fieldErrors.set(unlock ? "password" : "credential", t("diary.incorrect-password"));
      } else if (error instanceof ConnectError && error.code === Code.InvalidArgument) {
        fieldErrors.set("password", t("diary.password-length"));
      } else {
        showErrorToast(ConnectError.from(error).rawMessage);
      }
    }
  };

  return (
    <Dialog.Root open onOpenChange={(open) => !open && !isPending && onClose()}>
      <Dialog.Popup closeLabel={t("common.close")}>
        <Dialog.Title>{title}</Dialog.Title>
        <form className="flex flex-col gap-4" onSubmit={submit} noValidate>
          {!unlock && (
            <Field.Root invalid={Boolean(fieldErrors.errors.credential)}>
              <Field.Label>
                {t(reset ? "diary.account-password" : mode === "set" ? "diary.current-password-if-set" : "diary.current-password")}
              </Field.Label>
              <Input
                type="password"
                autoComplete="current-password"
                value={credential}
                onChange={(event) => {
                  setCredential(event.target.value);
                  fieldErrors.clear("credential");
                }}
              />
              {fieldErrors.errors.credential && <Field.Error match>{fieldErrors.errors.credential}</Field.Error>}
            </Field.Root>
          )}
          <Field.Root invalid={Boolean(fieldErrors.errors.password)}>
            <Field.Label>{t(unlock ? "diary.password" : "auth.new-password")}</Field.Label>
            <Input
              type="password"
              autoComplete={unlock ? "current-password" : "new-password"}
              value={password}
              onChange={(event) => {
                setPassword(event.target.value);
                fieldErrors.clear("password");
              }}
            />
            {fieldErrors.errors.password && <Field.Error match>{fieldErrors.errors.password}</Field.Error>}
          </Field.Root>
          <Dialog.Footer>
            <Button variant="ghost" onClick={onClose} disabled={isPending}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant="primary" loading={isPending}>
              {unlock ? title : t("common.save")}
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
