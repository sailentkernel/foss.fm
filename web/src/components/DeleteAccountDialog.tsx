import { useEffect, useRef, useState } from "react";
import { send } from "../api/client";

export function DeleteAccountDialog({ username, own = false, onClose, onDeleted }: {
  username: string; own?: boolean; onClose: () => void; onDeleted: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [confirmation, setConfirmation] = useState("");
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);

  async function remove() {
    if (confirmation !== username || working) return;
    setWorking(true);
    setError("");
    try {
      await send(own ? "auth/account" : "admin/accounts", "DELETE", own ? { confirmation } : { username, confirmation });
      onDeleted();
    } catch (err) {
      setError((err as Error).message);
      setWorking(false);
    }
  }

  return <dialog ref={dialog} className="admin-dialog" aria-labelledby="delete-account-title"
    aria-describedby="delete-account-description" onCancel={event => { event.preventDefault(); if (!working) onClose(); }}>
    <h2 id="delete-account-title">{own ? "Delete your account?" : `Delete ${username}?`}</h2>
    <p id="delete-account-description">This permanently deletes the profile and listening history and revokes all sessions and receiver keys.</p>
    <form className="source-form" onSubmit={event => { event.preventDefault(); void remove(); }}>
      <label>Type <strong>{username}</strong> to confirm
        <input type="text" autoComplete="off" autoCapitalize="none" spellCheck={false} value={confirmation} disabled={working}
          onChange={event => setConfirmation(event.target.value)} />
      </label>
      <div className="settings-actions">
        <button type="button" className="settings-button" disabled={working} onClick={onClose}>Cancel</button>
        <button className="settings-button danger" disabled={working || confirmation !== username}>
          {working ? "Deleting…" : "Delete account"}
        </button>
      </div>
    </form>
    {error && <p className="settings-error" role="alert">{error}</p>}
  </dialog>;
}
