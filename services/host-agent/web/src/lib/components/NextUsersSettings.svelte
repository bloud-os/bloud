<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Button from './Button.svelte';
	import DeleteUserModal from './DeleteUserModal.svelte';
	import Icon from './Icon.svelte';
	import type { ManagedUserInfo as ManagedUser } from '$lib/clients/generated/types';
	import { select, useUsers } from '$lib/store';
	import type { Role } from '$lib/types';
	import { deleteBlocked, demoteBlocked, guardUserRow } from '$lib/utils/userGuard';

	// The list, the read state and the three writes. A pending member carries id 0,
	// so rows are keyed by username.
	const users = useUsers();
	const currentUser = select((s) => s.session.user);

	// The create form's fields derive from nothing, so they stay plain local state.
	let newUsername = $state('');
	let newPassword = $state('');
	let newRole = $state<Role>('member');
	// The user whose deletion is being confirmed, not the one already deleted:
	// the dialog has to name its target while it is still open.
	let pendingDelete = $state<string | null>(null);

	function rowGuard(user: ManagedUser) {
		return guardUserRow(user, users.list, currentUser.current?.username ?? null);
	}

	function handleCreateUser() {
		if (!newUsername || !newPassword) return;
		users.create({ username: newUsername, password: newPassword, role: newRole });
		newUsername = '';
		newPassword = '';
		newRole = 'member';
	}

	/** Close first, then let the claim remove the row. A failure is a toast. */
	function handleDeleteUser(username: string) {
		pendingDelete = null;
		users.remove(username);
	}

	function handleToggleRole(user: ManagedUser) {
		users.setRole(user.username, user.is_admin ? 'member' : 'admin');
	}
</script>

<section class="sgroup" aria-labelledby="settings-accounts">
	<h2 id="settings-accounts">Accounts</h2>
	<div class="card">
		{#if users.loading}
			<p class="loading" role="status">Loading users...</p>
		{:else}
			{#if users.list.length > 0}
				<div class="user-list">
					{#each users.list as u (u.username)}
						{@const guard = rowGuard(u)}
						<div class="user-row">
							<span class="avatar" aria-hidden="true">
								{u.username.charAt(0).toUpperCase()}
							</span>
							<div class="user-info">
								<b>
									<span class="user-name">{u.username}</span>
									<span class="badge">{u.is_admin ? 'Admin' : 'Member'}</span>
								</b>
								{#if guard.reason}
									<span class="user-reason" id={`guard-${u.username}`}>
										<Icon name="info" size={13} />
										{guard.reason}
									</span>
								{/if}
							</div>
							<div class="uact">
								<Button
									variant="ghost"
									size="sm"
									onclick={() => handleToggleRole(u)}
									title={guard.reason || (u.is_admin ? 'Demote to member' : 'Promote to admin')}
									aria-describedby={guard.reason ? `guard-${u.username}` : undefined}
									disabled={demoteBlocked(guard)}
								>
									{u.is_admin ? 'Make Member' : 'Make Admin'}
								</Button>
								<Button
									variant="danger"
									size="sm"
									onclick={() => (pendingDelete = u.username)}
									title={guard.reason || `Delete ${u.username}`}
									aria-describedby={guard.reason ? `guard-${u.username}` : undefined}
									disabled={deleteBlocked(guard)}
								>
									Delete
								</Button>
							</div>
						</div>
					{/each}
				</div>
			{:else}
				<p class="empty-users">No users found.</p>
			{/if}

			<div class="divider" aria-hidden="true"></div>

			<form
				class="create-user-form"
				onsubmit={(e) => {
					e.preventDefault();
					handleCreateUser();
				}}
			>
				<h3>Add a user</h3>
				<div class="form-grid">
					<div class="field">
						<label for="new-username">Username</label>
						<!-- The server rejects a username shorter than 3, longer than 30, or
						     holding anything but letters, numbers and underscores, so the form
						     carries the same limits before a request leaves. -->
						<input
							id="new-username"
							class="input"
							type="text"
							placeholder="e.g. sam"
							autocomplete="username"
							autocapitalize="none"
							bind:value={newUsername}
							required
							minlength={3}
							maxlength={30}
							pattern="[a-zA-Z0-9_]+"
						/>
					</div>
					<div class="field">
						<label for="new-password">Password</label>
						<!-- new-password, not off: a password manager will offer to generate
						     here, which is the right answer for a credential the operator is
						     creating for someone else and will never type twice. -->
						<input
							id="new-password"
							class="input"
							type="password"
							placeholder="Temporary password"
							autocomplete="new-password"
							bind:value={newPassword}
							required
							minlength={8}
						/>
					</div>
					<div class="field full">
						<label for="new-role">Role</label>
						<select id="new-role" class="input select" bind:value={newRole}>
							<option value="member">Member</option>
							<option value="admin">Admin</option>
						</select>
					</div>
				</div>
				<div class="actions">
					<Button
						variant="primary"
						size="sm"
						type="submit"
						disabled={!newUsername.trim() || !newPassword}
					>
						Create User
					</Button>
				</div>
			</form>
		{/if}

		{#if users.error}
			<div class="error-message" role="alert">{users.error}</div>
		{/if}
	</div>
</section>

<DeleteUserModal
	username={pendingDelete}
	onclose={() => (pendingDelete = null)}
	onconfirm={handleDeleteUser}
/>

<style>
	.sgroup {
		font-family: var(--font-sans);
		font-size: 13.5px;
		line-height: 1.45;
		color: var(--color-text);
	}

	.sgroup > h2 {
		margin: 0 0 6px 6px;
		font-family: var(--font-sans);
		font-size: 0.74rem;
		font-weight: 600;
		color: var(--color-text-muted);
	}

	.card {
		padding: 4px 16px 18px;
		background: var(--color-accent-softer);
		border: 1px solid var(--color-border);
		border-radius: 22px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.user-list {
		display: flex;
		flex-direction: column;
		gap: 8px;
		margin-top: 12px;
	}

	.user-row {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 10px;
		border-radius: 14px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
	}

	.avatar {
		display: grid;
		place-items: center;
		flex: none;
		width: 36px;
		height: 36px;
		border-radius: 50%;
		background: var(--color-accent-softer);
		color: var(--color-accent-solid);
		font-size: 13px;
		font-weight: 700;
	}

	.user-info {
		flex: 1;
		min-width: 0;
	}

	.user-info b {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		font-size: 13.5px;
	}

	.user-name {
		min-width: 0;
		overflow-wrap: anywhere;
	}

	.badge {
		flex: none;
		padding: 2px 8px;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.01em;
	}

	.user-reason {
		display: flex;
		align-items: flex-start;
		gap: 5px;
		margin-top: 3px;
		font-size: 12px;
		line-height: 1.4;
		color: var(--color-text-muted);
	}

	.user-reason :global(.icon) {
		margin-top: 2px;
	}

	.uact {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
		justify-content: flex-end;
		margin-left: auto;
	}

	.empty-users {
		margin: 12px 0 0;
		color: var(--color-text-muted);
		font-style: italic;
	}

	.divider {
		height: 1px;
		margin: 16px 0;
		background: var(--color-border);
	}

	.create-user-form h3 {
		margin: 0;
		font-size: 13px;
		font-weight: 600;
	}

	.form-grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 10px;
		margin-top: 8px;
	}

	.form-grid .full {
		grid-column: 1 / -1;
	}

	.field > label {
		display: block;
		margin-bottom: 5px;
		font-size: 12px;
		font-weight: 600;
		color: var(--color-text-secondary);
	}

	.input {
		height: 44px;
		width: 100%;
		padding: 0 13px;
		border: 1px solid var(--color-border-strong);
		border-radius: 12px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 13.5px;
		transition:
			border-color 0.18s,
			box-shadow 0.18s;
	}

	.input:focus {
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent-solid) 16%, transparent);
	}

	.input::placeholder {
		color: var(--color-text-muted);
	}

	.select {
		appearance: none;
		padding-right: 34px;
		background-image:
			linear-gradient(45deg, transparent 50%, var(--color-text-muted) 50%),
			linear-gradient(135deg, var(--color-text-muted) 50%, transparent 50%);
		background-position:
			calc(100% - 17px) 19px,
			calc(100% - 12px) 19px;
		background-size:
			5px 5px,
			5px 5px;
		background-repeat: no-repeat;
	}

	.actions {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 12px;
	}

	.loading {
		margin: 12px 0 0;
		padding: 20px 0;
		text-align: center;
		font-size: 13px;
		color: var(--color-text-muted);
	}

	.error-message {
		margin-top: 12px;
		padding: 10px 12px;
		border-radius: 14px;
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 25%, transparent);
		font-size: 12.5px;
		line-height: 1.45;
		color: var(--color-error);
	}

	@media (max-width: 900px) {
		.card {
			padding: 4px 13px 16px;
		}

		.form-grid {
			grid-template-columns: 1fr;
		}
	}

	@media (max-width: 520px) {
		.user-row {
			flex-wrap: wrap;
		}

		.uact {
			width: 100%;
			margin-left: 0;
			justify-content: flex-start;
		}
	}
</style>
