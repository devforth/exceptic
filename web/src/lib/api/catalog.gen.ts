// Generated from the catalog of internal/api by TestTypeScriptCatalog; do not edit: make api-types.

/** An RFC 3339 time in UTC. */
export type IsoTime = string;

/** Where the web app's requests go. */
export const apiPrefix = '/api/ui/';

/** The largest page of a list. */
export const maxLimit = 100;

/** Inputs and outputs of every request the web app may make. */
export interface Endpoints {
	apply_issue_action: {
		in: {
			/** What to do with the issues. */
			action: 'resolve' | 'ignore' | 'reopen' | 'delete';
			/** The issues; issues deleted meanwhile are skipped. */
			issue_ids: string[];
			/** With ignore only: unresolved again after this time. */
			ignore_for?: '' | '1h' | '24h' | '7d' | '30d';
			/** With ignore only: unresolved again once it happens this many more times. */
			ignore_until_events?: number;
		};
		out: {
			action: string;
			issues: number;
		};
	};
	confirm_email: {
		in: {
			/** The address the code was mailed to. */
			email: string;
			/** The 6-digit code from the email. */
			code: string;
		};
		out: {
			email: string;
			confirmed: boolean;
			state: string;
			verified_at?: IsoTime | null;
			notice?: string;
			message: string;
		};
	};
	count_audit: {
		in: {
			/** Only changes of these users (ids from list_users). */
			user_id?: string[] | null;
			/** Only changes of these kinds of record. */
			resource?: ('issue' | 'log' | 'project' | 'connection' | 'user' | 'session' | 'agent')[] | null;
			/** Only these actions. */
			action?: ('create' | 'edit' | 'delete' | 'restore' | 'pause' | 'resume' | 'reset_key' | 'reset_password' | 'retry' | 'confirm' | 'unlink_google')[] | null;
			/** Project names or IDs: only changes about one of them. */
			project?: string[] | null;
			/** Text in the user's name or email, the agent, the address, or the record's name or ID. */
			query?: string;
			/** RFC 3339 time: only changes at or after it. */
			since?: string;
			/** RFC 3339 time: only changes before it. */
			until?: string;
		};
		out: {
			count: number;
			more?: boolean;
		};
	};
	count_deliveries: {
		in: {
			/** Only this connection. */
			connection_id?: string;
			/** Delivery status; every status when empty. */
			status?: '' | 'pending' | 'sent' | 'failed';
		};
		out: {
			count: number;
			more?: boolean;
		};
	};
	count_issues: {
		in: {
			/** Project names or IDs; every project when empty. */
			project?: string[] | null;
			/** Issue status, unresolved by default; all for every status. */
			status?: '' | 'unresolved' | 'resolved' | 'ignored' | 'all';
			/** Issue levels; every level when empty. */
			level?: ('debug' | 'info' | 'warning' | 'error' | 'fatal')[] | null;
			/** Text in the issue title or location. */
			query?: string;
			/** RFC 3339 time, e.g. 2026-11-11T10:00:00Z: only issues with an event at or after it. */
			since?: string;
			/** RFC 3339 time: only issues with an event before it. */
			until?: string;
			/** What since/until apply to; by default any event of the issue, its first or last seen time included. */
			date_by?: '' | 'event' | 'first_seen' | 'last_seen';
		};
		out: {
			count: number;
			more?: boolean;
		};
	};
	count_logs: {
		in: {
			/** Project names or IDs; every project when empty. */
			project?: string[] | null;
			/** Log levels; every level when empty. */
			level?: ('trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal')[] | null;
			/** Text in the log line. */
			query?: string;
			/** Only logs of this trace (see get_issue). */
			trace_id?: string;
			/** RFC 3339 time: only logs at or after it. */
			since?: string;
			/** RFC 3339 time: only logs before it. */
			until?: string;
		};
		out: {
			count: number;
			more?: boolean;
			stopped?: boolean;
			searched_to?: IsoTime | null;
			from_id?: number;
		};
	};
	create_connection: {
		in: {
			/** email, telegram or slack. */
			type: string;
			/** email: an address confirmed with start_email_verification and confirm_email. */
			email?: string;
			/** A name; empty names it after the address or chat. */
			name?: string | null;
			/** Every project, including future ones; false sends only for projects. */
			all_projects?: boolean | null;
			/** Project names or IDs; an empty list means every project, unless all_projects is false. */
			projects?: string[] | null;
			/** Issue levels to notify about (default: the levels recorded by default). */
			levels?: ('debug' | 'info' | 'warning' | 'error' | 'fatal')[] | null;
			/** Send notifications (default true). */
			active?: boolean | null;
			/** Link to the issue in this panel (default true for email, false for chats, which may be public). */
			include_issue_link?: boolean | null;
			/** telegram: the bot token from @BotFather. */
			bot_token?: string;
			/** telegram: the chat ID (negative for groups) or @channel. */
			chat_id?: string;
			/** slack: an incoming webhook URL. */
			webhook_url?: string;
			/** slack: a bot token (xoxb-...) instead of a webhook; the bot also posts the agent prompt in a thread. */
			slack_bot_token?: string;
			/** slack: the channel ID the bot is invited to. */
			slack_channel?: string;
		};
		out: {
			id: string;
			name: string;
			type: string;
			email?: string;
			destination: string;
			all_projects: boolean;
			projects?: string[] | null;
			project_ids?: number[] | null;
			levels: string[] | null;
			active: boolean;
			confirmed: boolean;
			include_issue_link: boolean;
			delivery?: {
				pending?: number;
				retrying?: number;
				failed?: number;
				last_sent_at?: IsoTime | null;
				last_error?: string;
				failing?: boolean;
			} | null;
		};
	};
	create_project: {
		in: {
			/** Lowercase letters, digits, '-' and '_', starting with a letter or digit, not digits only (that reads as an ID): backend, frontend, worker. */
			name: string;
			/** #rrggbb, or empty for the palette color. */
			color?: string | null;
			/** Log levels to store; an empty list stores none. Events of every level are stored. */
			log_levels?: ('trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal')[] | null;
			/** Percent of MAX_DATABASE_SIZE the project may hold, in steps of 5; above it the cleanup deletes its own data first. 100: no limit of its own. */
			disk_share?: number | null;
			/** Sites whose browsers may send to the project, as scheme://host[:port] (https://app.example.com, https://*.example.com for subdomains); an empty list: any site. Backend SDKs are not affected. */
			allowed_origins?: string[] | null;
		};
		out: {
			id: number;
			name: string;
			dsn?: string;
			log_levels: string[] | null;
			paused?: boolean;
			color?: string;
			shown_color: string;
			disk_share: number;
			allowed_origins: string[] | null;
		};
	};
	create_user: {
		in: {
			/** Email address, the login. */
			email: string;
			/** Display name. */
			name?: string;
			/** The role. */
			role: 'admin' | 'user';
			/** Every project, including future ones (only someone who has every project may give it). */
			all_projects?: boolean | null;
			/** Project names or IDs the user sees, when all_projects is not true; an empty list: none. */
			projects?: string[] | null;
		};
		out: {
			user: {
				all_projects: boolean;
				project_ids: number[] | null;
				projects: string[] | null;
				id: string;
				email: string;
				name?: string;
				display_name: string;
				role: string;
				must_change_password?: boolean;
				created_at: IsoTime;
				last_login_at?: IsoTime | null;
				last_active_at?: IsoTime | null;
				google_linked?: boolean;
			};
			temporary_password: string;
			note: string;
		};
	};
	delete_connection: {
		in: {
			/** id from list_connections. */
			connection_id: string;
		};
		out: {
			done: string;
		};
	};
	delete_logs: {
		in: {
			/** The logs to delete; logs deleted meanwhile are skipped. */
			log_ids: number[];
		};
		out: {
			deleted: number;
		};
	};
	delete_project: {
		in: {
			/** Project name or ID. */
			project: string;
		};
		out: {
			done: string;
		};
	};
	delete_user: {
		in: {
			/** id from list_users. */
			user_id: string;
		};
		out: {
			done: string;
		};
	};
	disconnect_agent: {
		in: {
			/** grant_id from list_agents. */
			grant_id: string;
		};
		out: {
			done: string;
		};
	};
	end_session: {
		in: {
			/** id from list_users; empty: yourself. */
			user_id?: string;
			/** id from get_activity. */
			session_id: string;
		};
		out: void;
	};
	get_activity: {
		in: {
			/** id from list_users; empty: yourself. */
			user_id?: string;
		};
		out: {
			sessions: {
				id: string;
				method?: string;
				address?: string;
				browser?: string;
				created_at: IsoTime;
				last_active_at: IsoTime;
				expires_at: IsoTime;
				current?: boolean;
			}[] | null;
			sign_ins: {
				at: IsoTime;
				method: string;
				result: string;
				address?: string;
				browser?: string;
			}[] | null;
			google_linked_at?: IsoTime | null;
		};
	};
	get_audit_entry: {
		in: {
			/** The entry's id from list_audit. */
			id: number;
		};
		out: {
			id: number;
			created_at: IsoTime;
			user_id?: string;
			user_name: string;
			user_email?: string;
			user_role?: string;
			source: string;
			agent?: string;
			ip?: string;
			resource: string;
			action: string;
			record_id: string;
			record_name?: string;
			project_ids: number[] | null;
			projects: string[] | null;
			before: Record<string, unknown>;
			after: Record<string, unknown>;
			exists?: boolean;
			item_count?: number;
			items: {
				record_id: string;
				record_name?: string;
				project?: string;
				before: Record<string, unknown>;
				after: Record<string, unknown>;
				exists?: boolean;
			}[] | null;
		};
	};
	get_connection: {
		in: {
			/** id from list_connections. */
			connection_id: string;
		};
		out: {
			id: string;
			name: string;
			type: string;
			email?: string;
			confirmed: boolean;
			verified_at?: IsoTime | null;
			all_projects: boolean;
			project_ids: number[] | null;
			levels: string[] | null;
			active: boolean;
			include_issue_link: boolean;
			chat_id?: string;
			slack_channel?: string;
			saved_telegram_token?: string;
			saved_webhook_url?: string;
			saved_slack_bot_token?: string;
			secret_readable: boolean;
			retrying: number;
		};
	};
	get_connection_defaults: {
		in: Record<string, never>;
		out: {
			types: {
				type: string;
				available: boolean;
				reason?: string;
				include_issue_link: boolean;
				name_placeholder: string;
			}[] | null;
			default_type: string;
			levels: string[] | null;
			all_projects: boolean;
			project_ids: number[] | null;
			issue_links_available: boolean;
		};
	};
	get_issue_details: {
		in: {
			/** Issue ID. */
			issue_id: string;
			/** An event of this issue (UUID or 32 hex); the latest when empty. */
			event_id?: string;
		};
		out: {
			issue: {
				id: string;
				project: string;
				title: string;
				location?: string;
				level: string;
				status: string;
				event_count: number;
				not_stored?: number;
				stored_events: number;
				first_seen: IsoTime;
				last_seen: IsoTime;
				resolved_at?: IsoTime | null;
				ignored_until?: IsoTime | null;
				ignore_events_left?: number;
				mcp_reference?: string;
			};
			agent_prompt: string;
			history: {
				from: string;
				to: string;
				name?: string;
				by_event?: boolean;
				by_expiry?: boolean;
				via_mcp?: boolean;
				event_id?: string;
				created_at: IsoTime;
			}[] | null;
			events: {
				items: {
					event_id: string;
					timestamp: IsoTime;
					level: string;
					environment?: string;
					release?: string;
					trace_id?: string;
					received_at: IsoTime;
				}[] | null;
				next_cursor?: string;
			};
			event_state: 'shown' | 'unreadable' | 'missing' | 'none';
			event?: {
				event_id: string;
				timestamp: IsoTime;
				clock_drift?: string;
				thinned?: boolean;
				platform?: string;
				environment?: string;
				release?: string;
				server_name?: string;
				sdk?: string;
				trace_id?: string;
				trace_has_logs?: boolean;
				message?: string;
				exceptions: ({
					type?: string;
					value?: string;
					handled?: boolean | null;
					frames: ({
						function?: string;
						location?: string;
						line?: number;
						column?: number;
						in_app?: boolean;
						source_lines: {
							number: number;
							text: string;
							current?: boolean;
						}[] | null;
						vars?: string;
					})[] | null;
				})[] | null;
				breadcrumbs: ({
					timestamp?: IsoTime | null;
					category?: string;
					level?: string;
					message?: string;
					data?: string;
				})[] | null;
				request?: {
					method?: string;
					url?: string;
					headers: {
						name: string;
						value: string;
					}[] | null;
				} | null;
				tags: {
					name: string;
					value: string;
				}[] | null;
				user?: {
					id?: string;
					email?: string;
					username?: string;
					ip_address?: string;
				} | null;
				contexts: {
					name: string;
					value: string;
				}[] | null;
				related_logs: {
					time: IsoTime;
					level: string;
					body: string;
				}[] | null;
				logs_from_request?: boolean;
				logs_stopped?: boolean;
				payload: string;
			} | null;
		};
	};
	get_mcp_setup: {
		in: Record<string, never>;
		out: {
			url: string;
			server_name: string;
			claude_command: string;
			codex_command: string;
			project_config: string;
			token_set: boolean;
			unencrypted: boolean;
			ips_restricted: boolean;
		};
	};
	get_project: {
		in: {
			/** Project name or ID. */
			project: string;
		};
		out: {
			id: number;
			name: string;
			dsn?: string;
			log_levels: string[] | null;
			paused?: boolean;
			color?: string;
			shown_color: string;
			disk_share: number;
			allowed_origins: string[] | null;
		};
	};
	get_project_defaults: {
		in: Record<string, never>;
		out: {
			shown_color: string;
			log_levels: string[] | null;
			disk_share: number;
			allowed_origins: string[] | null;
			limit_bytes: number;
			limit: string;
			used: string;
		};
	};
	get_project_setup: {
		in: {
			/** Project ID. */
			project: number;
		};
		out: {
			id: number;
			name: string;
			dsn: string;
			connected: boolean;
			connected_at: IsoTime | null;
			received: boolean;
			platforms: {
				id: string;
				label: string;
				install: string;
				where: string;
				init: string;
				test: string;
				agent_prompt: string;
			}[] | null;
			paused: boolean;
			key_changed_at: IsoTime | null;
			created_at: IsoTime;
		};
	};
	get_session: {
		in: Record<string, never>;
		out: {
			user: {
				all_projects: boolean;
				project_ids: number[] | null;
				projects: string[] | null;
				id: string;
				email: string;
				name?: string;
				display_name: string;
				role: string;
				must_change_password?: boolean;
				created_at: IsoTime;
				last_login_at?: IsoTime | null;
				last_active_at?: IsoTime | null;
				google_linked?: boolean;
			};
			can_administer: boolean;
			app_name: string;
			unresolved_issues: number;
			project_colors: Record<string, string>;
			all_projects: boolean;
			assignable_roles: string[] | null;
			theme: string;
		};
	};
	get_storage: {
		in: {
			/** Only this project's part (name or ID); every project's when empty. */
			project?: string;
		};
		out: {
			used_bytes: number;
			used: string;
			limit_bytes: number;
			limit: string;
			percent: number;
			files_bytes: number;
			files: string;
			cleanup_start_percent: number;
			cleanup_stop_percent: number;
			other_bytes: number;
			other: string;
			projects: ({
				id: number;
				name: string;
				bytes: number;
				size?: string;
				last_received?: IsoTime | null;
				limit_bytes: number;
				dropped?: {
					kind: string;
					count: number;
					reason: string;
					reason_text: string;
				}[] | null;
				oldest: {
					logs_below_error?: IsoTime | null;
					error_logs?: IsoTime | null;
					errors?: IsoTime | null;
				};
			})[] | null;
		};
	};
	get_user: {
		in: {
			/** id from list_users. */
			user_id: string;
		};
		out: {
			user: {
				all_projects: boolean;
				project_ids: number[] | null;
				projects: string[] | null;
				id: string;
				email: string;
				name?: string;
				display_name: string;
				role: string;
				must_change_password?: boolean;
				created_at: IsoTime;
				last_login_at?: IsoTime | null;
				last_active_at?: IsoTime | null;
				google_linked?: boolean;
			};
			can_manage: boolean;
			can_take_over: boolean;
			take_over_reason?: string;
			access_editable: boolean;
			access_reason?: string;
		};
	};
	list_agents: {
		in: {
			/** Admins: a user they manage; the user the agent acts for when empty. */
			user_id?: string;
		};
		out: {
			user: string;
			user_id: string;
			owners?: {
				id: string;
				name: string;
			}[] | null;
			agents: ({
				grant_id: string;
				name: string;
				kind: string;
				created_at: IsoTime;
				last_used_at?: IsoTime | null;
				connected: boolean;
			})[] | null;
		};
	};
	list_audit: {
		in: {
			/** Only changes of these users (ids from list_users). */
			user_id?: string[] | null;
			/** Only changes of these kinds of record. */
			resource?: ('issue' | 'log' | 'project' | 'connection' | 'user' | 'session' | 'agent')[] | null;
			/** Only these actions. */
			action?: ('create' | 'edit' | 'delete' | 'restore' | 'pause' | 'resume' | 'reset_key' | 'reset_password' | 'retry' | 'confirm' | 'unlink_google')[] | null;
			/** Project names or IDs: only changes about one of them. */
			project?: string[] | null;
			/** Text in the user's name or email, the agent, the address, or the record's name or ID. */
			query?: string;
			/** RFC 3339 time: only changes at or after it. */
			since?: string;
			/** RFC 3339 time: only changes before it. */
			until?: string;
			/** Entries per page. @default 20 */
			limit?: number;
			/** next_cursor of the previous page. */
			cursor?: string;
		};
		out: {
			items: ({
				id: number;
				created_at: IsoTime;
				user_id?: string;
				user_name: string;
				user_email?: string;
				user_role?: string;
				source: string;
				agent?: string;
				ip?: string;
				resource: string;
				action: string;
				record_id: string;
				record_name?: string;
				project_ids: number[] | null;
				projects: string[] | null;
				before: Record<string, unknown>;
				after: Record<string, unknown>;
				exists?: boolean;
				item_count?: number;
			})[] | null;
			next_cursor?: string;
		};
	};
	list_audit_choices: {
		in: Record<string, never>;
		out: {
			resources: string[] | null;
			actions: string[] | null;
			user_ids: string[] | null;
			projects: string[] | null;
		};
	};
	list_cleanups: {
		in: Record<string, never>;
		out: {
			start_percent: number;
			stop_percent: number;
			files_percent: number;
			stale_percent: number;
			compaction_attempts: number;
			kept: number;
			runs: ({
				id: number;
				project?: {
					id: number;
					name: string;
				} | null;
				started_at: IsoTime;
				status: string;
				limit: string;
				size_before: string;
				compacted: string;
				size_after: string;
				freed: string;
				arrived?: string;
				size_now?: string;
				files?: string;
				stop: string;
				needed: string;
				deleted_steps: string;
				result: string;
				took: string;
				span?: string;
				between?: string;
				error?: string;
				steps: ({
					number: number;
					name: string;
					freed: string;
					took: string;
					deleting?: string;
					waiting?: string;
					writing?: string;
					deleted?: string;
					projects: {
						project: string;
						deleted: string;
					}[] | null;
				})[] | null;
				compaction?: {
					first?: boolean;
					status: string;
					running?: boolean;
					attempts?: number;
					files_before?: string;
					files_after?: string;
					freed?: string;
					files_grew?: boolean;
					took?: string;
					error?: string;
				} | null;
			})[] | null;
		};
	};
	list_connections: {
		in: Record<string, never>;
		out: {
			items: ({
				id: string;
				name: string;
				type: string;
				email?: string;
				destination: string;
				all_projects: boolean;
				projects?: string[] | null;
				project_ids?: number[] | null;
				levels: string[] | null;
				active: boolean;
				confirmed: boolean;
				include_issue_link: boolean;
				delivery?: {
					pending?: number;
					retrying?: number;
					failed?: number;
					last_sent_at?: IsoTime | null;
					last_error?: string;
					failing?: boolean;
				} | null;
			})[] | null;
			next_cursor?: string;
		};
	};
	list_deleted_projects: {
		in: Record<string, never>;
		out: {
			items: {
				id: number;
				name: string;
				label: string;
				color: string;
				deleted_at: IsoTime;
				purge_at: IsoTime;
				size_bytes: number;
				size: string;
			}[] | null;
			next_cursor?: string;
		};
	};
	list_deliveries: {
		in: {
			/** Only this connection. */
			connection_id?: string;
			/** Delivery status; every status when empty. */
			status?: '' | 'pending' | 'sent' | 'failed';
			/** Messages per page. @default 20 */
			limit?: number;
			/** next_cursor of the previous page. */
			cursor?: string;
		};
		out: {
			items: ({
				id: number;
				connection_id: string;
				message: string;
				project?: string;
				title?: string;
				issue_id?: string;
				items?: {
					message: string;
					project?: string;
					title?: string;
					issue_id?: string;
				}[] | null;
				more?: number;
				status: string;
				retrying: boolean;
				attempts: number;
				last_error?: string;
				created_at: IsoTime;
				updated_at: IsoTime;
				next_attempt_at: IsoTime;
			})[] | null;
			next_cursor?: string;
		};
	};
	list_issue_events: {
		in: {
			/** Issue ID. */
			issue_id: string;
			/** Events per page. @default 20 */
			limit?: number;
			/** next_cursor of the previous page. */
			cursor?: string;
		};
		out: {
			items: {
				event_id: string;
				timestamp: IsoTime;
				level: string;
				environment?: string;
				release?: string;
				trace_id?: string;
				received_at: IsoTime;
			}[] | null;
			next_cursor?: string;
		};
	};
	list_issue_levels: {
		in: Record<string, never>;
		out: {
			levels: string[] | null;
		};
	};
	list_issue_projects: {
		in: Record<string, never>;
		out: {
			projects: string[] | null;
		};
	};
	list_issues: {
		in: {
			/** Project names or IDs; every project when empty. */
			project?: string[] | null;
			/** Issue status, unresolved by default; all for every status. */
			status?: '' | 'unresolved' | 'resolved' | 'ignored' | 'all';
			/** Issue levels; every level when empty. */
			level?: ('debug' | 'info' | 'warning' | 'error' | 'fatal')[] | null;
			/** Text in the issue title or location. */
			query?: string;
			/** RFC 3339 time, e.g. 2026-11-11T10:00:00Z: only issues with an event at or after it. */
			since?: string;
			/** RFC 3339 time: only issues with an event before it. */
			until?: string;
			/** What since/until apply to; by default any event of the issue, its first or last seen time included. */
			date_by?: '' | 'event' | 'first_seen' | 'last_seen';
			/** Order, last_seen by default: a field newest or most first, with _asc the reverse; project A to Z, project_desc the reverse. */
			sort?: '' | 'project' | 'project_desc' | 'last_seen' | 'last_seen_asc' | 'first_seen' | 'first_seen_asc' | 'event_count' | 'event_count_asc';
			/** Issues per page. @default 20 */
			limit?: number;
			/** next_cursor of the previous page. */
			cursor?: string;
		};
		out: {
			items: ({
				id: string;
				project: string;
				title: string;
				location?: string;
				level: string;
				status: string;
				event_count: number;
				not_stored?: number;
				stored_events: number;
				first_seen: IsoTime;
				last_seen: IsoTime;
				resolved_at?: IsoTime | null;
				ignored_until?: IsoTime | null;
				ignore_events_left?: number;
				mcp_reference?: string;
			})[] | null;
			next_cursor?: string;
		};
	};
	list_log_levels: {
		in: Record<string, never>;
		out: {
			levels: string[] | null;
		};
	};
	list_log_projects: {
		in: Record<string, never>;
		out: {
			projects: string[] | null;
		};
	};
	list_logs: {
		in: {
			/** Project names or IDs; every project when empty. */
			project?: string[] | null;
			/** Log levels; every level when empty. */
			level?: ('trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal')[] | null;
			/** Text in the log line. */
			query?: string;
			/** Only logs of this trace (see get_issue). */
			trace_id?: string;
			/** RFC 3339 time: only logs at or after it. */
			since?: string;
			/** RFC 3339 time: only logs before it. */
			until?: string;
			/** Logs per page. @default 20 */
			limit?: number;
			/** next_cursor of the previous page. */
			cursor?: string;
			/** Logs to skip, newest first, for numbered pages; next_cursor is faster. Not with cursor. */
			offset?: number;
			/** Only logs with this ID or a greater one. */
			from_id?: number;
		};
		out: {
			items: ({
				id: number;
				time: IsoTime;
				project: string;
				level: string;
				body: string;
				trace_id?: string;
				issue?: {
					id: string;
					title: string;
				} | null;
			})[] | null;
			next_cursor?: string;
			stopped?: boolean;
			searched_to?: IsoTime | null;
		};
	};
	list_projects: {
		in: {
			/** Projects per page. @default 20 */
			limit?: number;
			/** next_cursor of the previous page. */
			cursor?: string;
		};
		out: {
			items: ({
				id: number;
				name: string;
				dsn?: string;
				log_levels: string[] | null;
				paused?: boolean;
				unresolved_issues: number;
				dropped?: {
					logs: number;
					events: number;
					since: IsoTime;
					last: IsoTime;
				} | null;
			})[] | null;
			next_cursor?: string;
		};
	};
	list_users: {
		in: Record<string, never>;
		out: {
			items: ({
				user: {
					all_projects: boolean;
					project_ids: number[] | null;
					projects: string[] | null;
					id: string;
					email: string;
					name?: string;
					display_name: string;
					role: string;
					must_change_password?: boolean;
					created_at: IsoTime;
					last_login_at?: IsoTime | null;
					last_active_at?: IsoTime | null;
					google_linked?: boolean;
				};
				can_manage: boolean;
				can_take_over: boolean;
				take_over_reason?: string;
				access_editable: boolean;
				access_reason?: string;
			})[] | null;
			next_cursor?: string;
		};
	};
	reset_project_key: {
		in: {
			/** Project ID. */
			project: number;
		};
		out: {
			id: number;
			name: string;
			dsn: string;
			connected: boolean;
			connected_at: IsoTime | null;
			received: boolean;
			platforms: {
				id: string;
				label: string;
				install: string;
				where: string;
				init: string;
				test: string;
				agent_prompt: string;
			}[] | null;
			paused: boolean;
			key_changed_at: IsoTime | null;
			created_at: IsoTime;
		};
	};
	reset_user_password: {
		in: {
			/** id from list_users. */
			user_id: string;
		};
		out: {
			user: {
				all_projects: boolean;
				project_ids: number[] | null;
				projects: string[] | null;
				id: string;
				email: string;
				name?: string;
				display_name: string;
				role: string;
				must_change_password?: boolean;
				created_at: IsoTime;
				last_login_at?: IsoTime | null;
				last_active_at?: IsoTime | null;
				google_linked?: boolean;
			};
			temporary_password: string;
			note: string;
		};
	};
	restore_project: {
		in: {
			/** A deleted project's name or ID (list_deleted_projects). */
			project: string;
			/** A new name, needed when another project took its name meanwhile. */
			name?: string;
		};
		out: {
			done: string;
		};
	};
	retry_connection: {
		in: {
			/** id from list_connections. */
			connection_id: string;
		};
		out: {
			done: string;
		};
	};
	send_test_message: {
		in: {
			/** id from list_connections. */
			connection_id: string;
		};
		out: {
			done: string;
		};
	};
	set_connection_active: {
		in: {
			/** id from list_connections. */
			connection_id: string;
			/** true sends notifications, false stops them. */
			active: boolean;
		};
		out: {
			id: string;
			name: string;
			type: string;
			email?: string;
			destination: string;
			all_projects: boolean;
			projects?: string[] | null;
			project_ids?: number[] | null;
			levels: string[] | null;
			active: boolean;
			confirmed: boolean;
			include_issue_link: boolean;
			delivery?: {
				pending?: number;
				retrying?: number;
				failed?: number;
				last_sent_at?: IsoTime | null;
				last_error?: string;
				failing?: boolean;
			} | null;
		};
	};
	set_project_active: {
		in: {
			/** Project name or ID. */
			project: string;
			/** false pauses recording, true resumes it. */
			active: boolean;
		};
		out: {
			id: number;
			name: string;
			dsn?: string;
			log_levels: string[] | null;
			paused?: boolean;
		};
	};
	set_theme: {
		in: {
			/** light or dark. */
			theme: 'light' | 'dark';
		};
		out: {
			theme: string;
		};
	};
	start_email_verification: {
		in: {
			/** The email address. */
			email: string;
		};
		out: {
			email: string;
			confirmed: boolean;
			state: string;
			verified_at?: IsoTime | null;
			notice?: string;
			message: string;
		};
	};
	test_chat: {
		in: {
			/** telegram or slack; with connection_id, its own type. */
			type?: string;
			/** A saved connection: its tokens fill the empty fields. */
			connection_id?: string;
			/** The name the test message shows. */
			name?: string;
			/** As the form has it. */
			include_issue_link?: boolean;
			/** telegram: the bot token from @BotFather. */
			bot_token?: string;
			/** telegram: the chat ID (negative for groups) or @channel. */
			chat_id?: string;
			/** slack: an incoming webhook URL. */
			webhook_url?: string;
			/** slack: a bot token (xoxb-...) instead of a webhook; the bot also posts the agent prompt in a thread. */
			slack_bot_token?: string;
			/** slack: the channel ID the bot is invited to. */
			slack_channel?: string;
		};
		out: {
			sent: boolean;
			message: string;
		};
	};
	unlink_google: {
		in: {
			/** id from list_users; empty: yourself. */
			user_id?: string;
		};
		out: void;
	};
	update_account_name: {
		in: {
			/** The new display name; empty shows the email. */
			name: string;
		};
		out: {
			all_projects: boolean;
			project_ids: number[] | null;
			projects: string[] | null;
			id: string;
			email: string;
			name?: string;
			display_name: string;
			role: string;
			must_change_password?: boolean;
			created_at: IsoTime;
			last_login_at?: IsoTime | null;
			last_active_at?: IsoTime | null;
			google_linked?: boolean;
		};
	};
	update_connection: {
		in: {
			/** id from list_connections. */
			connection_id: string;
			/** A name; empty names it after the address or chat. */
			name?: string | null;
			/** Every project, including future ones; false sends only for projects. */
			all_projects?: boolean | null;
			/** Project names or IDs; an empty list means every project, unless all_projects is false. */
			projects?: string[] | null;
			/** Issue levels to notify about (default: the levels recorded by default). */
			levels?: ('debug' | 'info' | 'warning' | 'error' | 'fatal')[] | null;
			/** Send notifications (default true). */
			active?: boolean | null;
			/** Link to the issue in this panel (default true for email, false for chats, which may be public). */
			include_issue_link?: boolean | null;
			/** telegram: the bot token from @BotFather. */
			bot_token?: string;
			/** telegram: the chat ID (negative for groups) or @channel. */
			chat_id?: string;
			/** slack: an incoming webhook URL. */
			webhook_url?: string;
			/** slack: a bot token (xoxb-...) instead of a webhook; the bot also posts the agent prompt in a thread. */
			slack_bot_token?: string;
			/** slack: the channel ID the bot is invited to. */
			slack_channel?: string;
		};
		out: {
			id: string;
			name: string;
			type: string;
			email?: string;
			destination: string;
			all_projects: boolean;
			projects?: string[] | null;
			project_ids?: number[] | null;
			levels: string[] | null;
			active: boolean;
			confirmed: boolean;
			include_issue_link: boolean;
			delivery?: {
				pending?: number;
				retrying?: number;
				failed?: number;
				last_sent_at?: IsoTime | null;
				last_error?: string;
				failing?: boolean;
			} | null;
		};
	};
	update_project: {
		in: {
			/** Project name or ID. */
			project: string;
			/** A new name. */
			name?: string | null;
			/** #rrggbb, or empty for the palette color. */
			color?: string | null;
			/** Log levels to store; an empty list stores none. Events of every level are stored. */
			log_levels?: ('trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal')[] | null;
			/** Percent of MAX_DATABASE_SIZE the project may hold, in steps of 5; above it the cleanup deletes its own data first. 100: no limit of its own. */
			disk_share?: number | null;
			/** Sites whose browsers may send to the project, as scheme://host[:port] (https://app.example.com, https://*.example.com for subdomains); an empty list: any site. Backend SDKs are not affected. */
			allowed_origins?: string[] | null;
		};
		out: {
			id: number;
			name: string;
			dsn?: string;
			log_levels: string[] | null;
			paused?: boolean;
			color?: string;
			shown_color: string;
			disk_share: number;
			allowed_origins: string[] | null;
		};
	};
	update_user: {
		in: {
			/** id from list_users. */
			user_id: string;
			/** Display name. */
			name?: string | null;
			/** The role. */
			role?: '' | 'admin' | 'user';
			/** Every project, including future ones (only someone who has every project may give it). */
			all_projects?: boolean | null;
			/** Project names or IDs the user sees, when all_projects is not true; an empty list: none. */
			projects?: string[] | null;
		};
		out: {
			all_projects: boolean;
			project_ids: number[] | null;
			projects: string[] | null;
			id: string;
			email: string;
			name?: string;
			display_name: string;
			role: string;
			must_change_password?: boolean;
			created_at: IsoTime;
			last_login_at?: IsoTime | null;
			last_active_at?: IsoTime | null;
			google_linked?: boolean;
		};
	};
}

/** How each request is sent, and what the app must know before offering it. */
export const endpoints = {
	apply_issue_action: { method: 'POST', admin: false, destructive: false, confirm: false },
	confirm_email: { method: 'POST', admin: false, destructive: false, confirm: false },
	count_audit: { method: 'GET', admin: false, destructive: false, confirm: false },
	count_deliveries: { method: 'GET', admin: false, destructive: false, confirm: false },
	count_issues: { method: 'GET', admin: false, destructive: false, confirm: false },
	count_logs: { method: 'GET', admin: false, destructive: false, confirm: false },
	create_connection: { method: 'POST', admin: false, destructive: false, confirm: true },
	create_project: { method: 'POST', admin: false, destructive: false, confirm: false },
	create_user: { method: 'POST', admin: false, destructive: false, confirm: true },
	delete_connection: { method: 'POST', admin: false, destructive: true, confirm: false },
	delete_logs: { method: 'POST', admin: true, destructive: true, confirm: false },
	delete_project: { method: 'POST', admin: true, destructive: false, confirm: true },
	delete_user: { method: 'POST', admin: false, destructive: true, confirm: false },
	disconnect_agent: { method: 'POST', admin: false, destructive: true, confirm: false },
	end_session: { method: 'POST', admin: false, destructive: false, confirm: true },
	get_activity: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_audit_entry: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_connection: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_connection_defaults: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_issue_details: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_mcp_setup: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_project: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_project_defaults: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_project_setup: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_session: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_storage: { method: 'GET', admin: false, destructive: false, confirm: false },
	get_user: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_agents: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_audit: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_audit_choices: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_cleanups: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_connections: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_deleted_projects: { method: 'GET', admin: true, destructive: false, confirm: false },
	list_deliveries: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_issue_events: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_issue_levels: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_issue_projects: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_issues: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_log_levels: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_log_projects: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_logs: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_projects: { method: 'GET', admin: false, destructive: false, confirm: false },
	list_users: { method: 'GET', admin: false, destructive: false, confirm: false },
	reset_project_key: { method: 'POST', admin: false, destructive: false, confirm: true },
	reset_user_password: { method: 'POST', admin: false, destructive: true, confirm: false },
	restore_project: { method: 'POST', admin: true, destructive: false, confirm: true },
	retry_connection: { method: 'POST', admin: false, destructive: false, confirm: false },
	send_test_message: { method: 'POST', admin: false, destructive: false, confirm: false },
	set_connection_active: { method: 'POST', admin: false, destructive: false, confirm: true },
	set_project_active: { method: 'POST', admin: false, destructive: false, confirm: true },
	set_theme: { method: 'POST', admin: false, destructive: false, confirm: false },
	start_email_verification: { method: 'POST', admin: false, destructive: false, confirm: false },
	test_chat: { method: 'POST', admin: false, destructive: false, confirm: false },
	unlink_google: { method: 'POST', admin: false, destructive: false, confirm: true },
	update_account_name: { method: 'POST', admin: false, destructive: false, confirm: false },
	update_connection: { method: 'POST', admin: false, destructive: false, confirm: true },
	update_project: { method: 'POST', admin: false, destructive: false, confirm: true },
	update_user: { method: 'POST', admin: false, destructive: false, confirm: true },
} as const;

/** Inputs and outputs of the plain requests: logins and credentials, which no endpoint handles. */
export interface PlainRequests {
	login_state: {
		in: {
			next?: string;
		};
		out: {
			app_name: string;
			redirect?: string;
			google?: boolean;
		};
	};
	login: {
		in: {
			email: string;
			password: string;
			next?: string;
		};
		out: {
			next: string;
			setup?: boolean;
		};
	};
	setup_admin: {
		in: {
			email: string;
			password: string;
			confirm_password: string;
		};
		out: void;
	};
	logout: {
		in: Record<string, never>;
		out: void;
	};
	change_password: {
		in: {
			current_password: string;
			password: string;
			confirm_password: string;
		};
		out: void;
	};
	personal_token: {
		in: Record<string, never>;
		out: {
			token: string;
			setup_prompt: string;
		};
	};
	authorization_request: {
		in: {
			query: string;
		};
		out: {
			client_name: string;
			client_site?: string;
			redirect_uri: string;
			form_token: string;
		};
	};
	authorization_decision: {
		in: {
			query: string;
			form_token: string;
			allow: boolean;
		};
		out: {
			redirect_url: string;
		};
	};
}

/** How each plain request is sent. */
export const plainRequests = {
	login_state: { method: 'GET' },
	login: { method: 'POST' },
	setup_admin: { method: 'POST' },
	logout: { method: 'POST' },
	change_password: { method: 'POST' },
	personal_token: { method: 'POST' },
	authorization_request: { method: 'GET' },
	authorization_decision: { method: 'POST' },
} as const;

/** The answer to a refused request: fields by input name, the record that already exists. */
export type ErrorBody = {
	error: string;
	fields?: Record<string, string>;
	duplicate?: {
		id: string;
		name: string;
	} | null;
};

/** The values input fields take. */
export const choices = {
	apply_issue_action: {
		action: ['resolve', 'ignore', 'reopen', 'delete'],
		ignore_for: ['1h', '24h', '7d', '30d'],
	},
	count_audit: {
		action: ['create', 'edit', 'delete', 'restore', 'pause', 'resume', 'reset_key', 'reset_password', 'retry', 'confirm', 'unlink_google'],
		resource: ['issue', 'log', 'project', 'connection', 'user', 'session', 'agent'],
	},
	count_deliveries: {
		status: ['pending', 'sent', 'failed'],
	},
	count_issues: {
		date_by: ['event', 'first_seen', 'last_seen'],
		level: ['debug', 'info', 'warning', 'error', 'fatal'],
		status: ['unresolved', 'resolved', 'ignored', 'all'],
	},
	count_logs: {
		level: ['trace', 'debug', 'info', 'warn', 'error', 'fatal'],
	},
	create_connection: {
		levels: ['debug', 'info', 'warning', 'error', 'fatal'],
	},
	create_project: {
		log_levels: ['trace', 'debug', 'info', 'warn', 'error', 'fatal'],
	},
	create_user: {
		role: ['admin', 'user'],
	},
	list_audit: {
		action: ['create', 'edit', 'delete', 'restore', 'pause', 'resume', 'reset_key', 'reset_password', 'retry', 'confirm', 'unlink_google'],
		resource: ['issue', 'log', 'project', 'connection', 'user', 'session', 'agent'],
	},
	list_deliveries: {
		status: ['pending', 'sent', 'failed'],
	},
	list_issues: {
		date_by: ['event', 'first_seen', 'last_seen'],
		level: ['debug', 'info', 'warning', 'error', 'fatal'],
		sort: ['project', 'project_desc', 'last_seen', 'last_seen_asc', 'first_seen', 'first_seen_asc', 'event_count', 'event_count_asc'],
		status: ['unresolved', 'resolved', 'ignored', 'all'],
	},
	list_logs: {
		level: ['trace', 'debug', 'info', 'warn', 'error', 'fatal'],
	},
	set_theme: {
		theme: ['light', 'dark'],
	},
	update_connection: {
		levels: ['debug', 'info', 'warning', 'error', 'fatal'],
	},
	update_project: {
		log_levels: ['trace', 'debug', 'info', 'warn', 'error', 'fatal'],
	},
	update_user: {
		role: ['admin', 'user'],
	},
} as const;

/** Event and log levels, highest first, as the app lists them. */
export const levels = {
	event: ['fatal', 'error', 'warning', 'info', 'debug'],
	log: ['fatal', 'error', 'warn', 'info', 'debug', 'trace']
} as const;

/** The color group a level is shown in, the other names SDKs use included. */
export const shownLevel = {
	debug: 'debug',
	info: 'info',
	warning: 'warning',
	error: 'error',
	fatal: 'error',
	trace: 'debug',
	warn: 'warning',
	critical: 'error',
	log: 'info',
} as const;

/** The limits of form fields, as the server checks them; a pattern must match the whole value. */
export const limits = {
	connectionName: 100,
	email: 254,
	displayName: 100,
	minPassword: 12,
	maxPassword: 256,
	projectName: 64,
	projectNamePattern: '[a-z][a-z0-9_\\-]*|[0-9][a-z0-9_\\-]*[a-z_\\-][a-z0-9_\\-]*',
	verificationCode: 6,
	telegramToken: '\\d+:[A-Za-z0-9_\\-]{20,}',
	telegramChat: '-?\\d+|@[A-Za-z0-9_]{5,}',
	slackToken: 'xoxb-[A-Za-z0-9\\-]{10,}',
	slackChannel: '#?[A-Za-z0-9._\\-]{1,80}',
} as const;

/** Issue statuses in the order of the status filter, with what each means. */
export const issueStatuses = [
	{ name: 'unresolved', meaning: 'still happening or not looked at yet' },
	{ name: 'resolved', meaning: 'fixed, reopens if the error happens again' },
	{ name: 'ignored', meaning: 'no notifications; for good, or until the time or number of events chosen when ignoring' },
] as const;

/** The most issues one action takes. */
export const maxActionIssues = 1000;

/** The events an issue stores a minute; the others only count (not_stored). */
export const eventsPerIssuePerMinute = 10;

/** How long one log search runs before it stops (count_logs, list_logs: stopped). */
export const logSearchSeconds = 20;

/** The days a deleted project stays restorable before its data is purged. */
export const deletedProjectKeepDays = 30;

/** The kind of a connected agent that is a personal token (list_agents). */
export const personalTokenKind = 'token';

/** The palette of project colors: a project follows it by its ID until it has its own color. */
export const projectPalette = [
	{ name: 'Blue', color: '#2563eb' },
	{ name: 'Pink', color: '#be185d' },
	{ name: 'Green', color: '#15803d' },
	{ name: 'Violet', color: '#7c3aed' },
	{ name: 'Orange', color: '#c2410c' },
	{ name: 'Teal', color: '#0f766e' },
	{ name: 'Indigo', color: '#4338ca' },
	{ name: 'Amber', color: '#a16207' },
	{ name: 'Cyan', color: '#0e7490' },
	{ name: 'Fuchsia', color: '#a21caf' },
] as const;

/** The steps of the cleanup by size in order; those that always run go in full, the rest only while needed. */
export const cleanupSteps = [
	{ name: 'logs older than a month', always: true },
	{ name: 'events older than a month beyond the newest of their issue', always: true },
	{ name: 'events of resolved and ignored issues but the latest', always: true },
	{ name: 'logs below error, oldest first', always: false },
	{ name: 'events below error but the latest of their issue', always: false },
	{ name: 'events beyond the newest of their issue', always: false },
	{ name: 'error and fatal logs', always: false },
	{ name: 'events older than a week', always: false },
	{ name: 'events of the last week', always: false },
	{ name: 'latest events of issues not seen for a week', always: false },
	{ name: 'whole issues', always: false },
] as const;

/** The numbers of the cleanup by size. */
export const cleanupRules = {
	startPercent: 90,
	stopPercent: 70,
	ageDays: 30,
	recentAgeDays: 7,
	oldEventsPerIssue: 20,
} as const;

/** A project's disk share of MAX_DATABASE_SIZE, in percent. */
export const diskShare = { min: 5, max: 100, step: 5 } as const;

/** What each role may do. */
export const roleSummaries = {
	admin: 'everything: every project, users, settings, deleting',
	user: 'issue statuses, logs, projects, notifications and users within their projects, and their own coding agents; not deleting projects or data, nor disk shares',
} as const;

/** The help of the settings pages: docs/ui.md by section and field label, docs/configuration.md by variable. */
export const help = {
	fields: {
		'Deleted projects': {
			'Deleted': 'When the project was deleted. Users and notification connections lost it then.',
			'Purged': 'When its issues, events and logs are deleted for good, unless the database fills up first: then deleted projects\' data goes before any other (Retention).',
			'Restore': 'Brings the project back with its data, its DSN and its place in the users and notification connections that had it; a connection the delete turned off is turned on again unless it was changed meanwhile (an unsubscribe too). Its old DSN works again: reset it on the Installation page if it leaked. When another project took its name meanwhile, it asks for a new one.',
			'Size': 'The data it still holds.',
		},
		'Dropped': {
			'database full, the cleanup catching up': 'The data reached MAX_DATABASE_SIZE before the cleanup freed room; logs stop first, errors a little later.',
			'held back by the SDK during a rate limit': 'The SDK reported it dropped these while the server told it to pause.',
			'not received whole': 'The body arrived too slowly, or the app hung up.',
			'over its part of the queue': 'The queue was filling up and the project held its part of it (Ingest), so one flooding project does not hold back the others.',
			'queue full, storing behind': 'The whole queue was full: the server receives faster than it stores (Ingest).',
			'rate limit': 'Over RATE_LIMIT_EVENTS_PER_MINUTE or RATE_LIMIT_LOGS_PER_MINUTE; the SDK pauses until the minute ends.',
			'server busy': 'Too many requests being read at once, the database failing, or the server stopping.',
			'the SDK\'s queue was full': 'The SDK reported it dropped these because its own send queue was full.',
			'too large': 'A request over the size a request may have.',
			'unreadable': 'Not a Sentry envelope, or a body that cannot be decoded.',
		},
		'Notifications': {
			'Active': 'Off: nothing is sent.',
			'Channel ID': 'The channel the Slack bot posts to (C0123456789, at the bottom of the channel details). Invite the bot first.',
			'Chat ID': 'The chat the bot writes to: a number (negative for groups) or @channel_name. To find it, write a message in the chat and press Find chat ID.',
			'Email address': 'Gets a 6-digit code first; nothing is sent until the code is entered.',
			'Include Open issue link': 'Adds a link to the issue page (needs PUBLIC_URL). Off by default for chats, which people outside the team may read.',
			'Incoming webhook URL': 'A Slack incoming webhook. Mattermost and Rocket.Chat webhooks work too.',
			'Levels': 'Levels that are sent; a new connection sends fatal and error. Events of other levels are still stored.',
			'Projects': 'Projects whose issues are sent. All projects includes ones added later.',
			'Slack bot token': 'Instead of a webhook: a bot token (xoxb-…) with the chat:write scope. The bot also puts a prompt for a coding agent in a thread under each error.',
			'Telegram bot token': 'The token @BotFather gives for your bot. Add the bot to the chat.',
			'Type': 'Email needs a mail server (SMTP_HOST). Telegram and Slack need only their tokens.',
		},
		'Projects': {
			'Allowed domains': 'Sites whose browsers may send to the project, e.g. https://app.example.com or https://*.example.com. Empty: any site. Backend apps are not checked.',
			'Color': 'The color of the project\'s badge in lists and emails.',
			'DSN': 'The address the app\'s Sentry SDK sends to. Safe to put in browser code: it only allows sending to this project. Reset DSN on the Installation page gives a new one and stops the old one; the project shows as connected again once an app sends with the new one.',
			'Disk share': 'The part of MAX_DATABASE_SIZE the project may take. When it reaches 90% of it, the project\'s own least useful data (Retention) is deleted down to 70% of its share, so a flood in one project does not push out the others. 100% means no limit of its own. Only admins change it.',
			'Dropped': 'The logs and events not stored, or held back by the app\'s SDK, since the first of them, kept across restarts until none is dropped for 7 days. A project that only had whole requests refused (too large, unreadable, not received whole, server busy) shows only the last 24 hours. Under the storage bar, the same for all projects you see together, since the earliest of them.',
			'Dropped by reason': 'What was sent in the last 24 hours and not stored, by reason (below). Resets on restart.',
			'History kept': 'The oldest record of each kind still stored. When the database is full, the least useful data goes first (Retention).',
			'Logs': 'Log levels to store; others are dropped. Errors of every level are always stored.',
			'Paused': 'While paused, nothing the project\'s apps send is stored or notified.',
		},
		'Users': {
			'Email': 'The login. Set once, when the user is added; for another one, delete the user and add a new one.',
			'Projects': 'Projects the user sees, in the UI and through their coding agents. Only for the role user: an admin sees every project. All projects includes ones added later.',
			'Role': 'What the user may do. An admin gives admin or user; a user gives user only.',
		},
	},
	settings: {
		MAX_DATABASE_SIZE: 'When the data reaches 90% of it, the least useful data is deleted until it is at 70%. If apps send faster than that, new logs are refused from 100% and new errors from 105%, until the cleanup catches up. Under a flood the files exceed it for a while (deleted data not yet compacted), so give the disk more (Resources). At least 500MB.',
	}
} as const;
