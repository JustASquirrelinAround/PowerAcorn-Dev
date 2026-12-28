# Connect your first UPS

If you want to try the dashboard without hardware, [run the demo](../README.md#run-the-demo). For a Linux server connected to a UPS, follow these steps.

1. [Install the signed release](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md) and choose an administrator password. If NUT already protects this host, leave it running.
2. On a phone or computer on the same network, open the HTTPS address shown in the terminal and sign in. [Check access from another device](INSTALL.md#check-access-from-another-device) if the page won’t open.
3. Open **UPS devices → Add a UPS**. If NUT already monitors your device, choose **Remember these UPS devices**. Otherwise, connect the USB data cable, select the UPS, give it a name and review the driver. Leave power connected. For a permissions error, follow [Fix USB permissions](INSTALL.md#first-nut-setup).
4. Confirm the readings on **UPS monitor**. By default, anyone who can reach the dashboard can see readings. Change this in **Settings → Sharing and access**.
5. Open **Shutdown → This server** and [check native protection](NATIVE-PROTECTION.md). On stable utility power, trace the server’s power cable to the correct UPS. Only use guided setup if the server has one supply, no other computer controls the UPS and all connected equipment can safely lose power. The UPS may cut power to every outlet after the server shuts down.
6. Under **Alerts → Set up email alerts**, choose a provider, recipient and events. Save, check the connection and send a test email.

## Optional preferences and other equipment

Choose a date format and a 12-hour or 24-hour clock during USB setup or your first NUT import. You can change them later in **Settings → Preferences → Date and time**. Each browser remembers its own choices. Once a format or device is saved, later NUT imports skip these controls.

With more than one UPS, **Server UPS** identifies the supply in the server’s managed NUT rule. Choosing a different UPS changes the readings you see. To check the server’s own rule, open **Shutdown → This server**.

Open **UPS monitor → Setup checklist** to see what’s done. Select a row to finish setup or review it. **Hide checklist** removes it from this browser. To bring it back, turn on **Setup checklist** in **Settings → Preferences**.

To protect a router, NAS or computer, go to **Shutdown → Other devices → Add device**. Leave **SSH** selected. [Choose a device guide](INSTALL.md#remote-device-shutdown) and follow its instructions. Enter the device password twice. When you see **Passwords match**, select **Next** to check the login. Choose the shutdown threshold and review the permission check before saving. Allow enough time for this device to shut down before the PowerAcorn server. Windows forces apps to close by default, which can lose unsaved work. Check the command and timing in **Preview**. Turn **Automatic shutdown** on and enter the PowerAcorn administrator password once. Check that the switch shows **On**. For automatic startup, set **Turn on when power returns** on the device itself.

Check your exact model and firmware. Some Synology DSM versions require fixed UPS names or credentials. If yours does, this sharing option cannot configure it. Even a successful permission check cannot prove a UniFi console will power off. Neither vendor has passed hardware qualification.

Once you turn on automatic shutdown, sign in and select the UPS on **UPS monitor**. Look below the charge and runtime bars for device names and shutdown limits. Follow each amber line to the device and its shutdown limit. The highest limit appears first. Nearby limits share a mark. If four or more devices use the same bar, it shows a count and range such as **4 devices · 3 to 8 min**. Look under **Automatic shutdown** for their names and exact settings. This section disappears when all names fit on the bars. The large runtime number is the current estimate. A label such as **27 min before outage** appears above the bar only while the UPS runs on battery. Runtime can rise past it as equipment switches off. If PowerAcorn missed the start of the outage, the small number shows the end of the scale instead. **Automatic shutdown** lists devices that wait for a set time on battery or a low battery alert. It also shows limits for any readings the UPS can’t report. Check **History → Shutdowns** for the result of an actual outage.

If your NAS already monitors the UPS with Network UPS Tools (NUT), select **NUT – Device shuts itself down** under **Shutdown → Other devices**. Set the shutdown timing on the NAS. To let it read UPS status from this server, check [NUT network sharing](INSTALL.md#nut-network-sharing) under **Shutdown → This server**. Sharing requires optional listener support in NUT 2.8.2 or later.

## Where to make changes

| I want to… | Open | What to look for |
| --- | --- | --- |
| Recover my password | Sign in → Forgot password? | [Reset it on the Linux server](INSTALL.md#recover-a-forgotten-password). |
| Resume USB setup | UPS monitor → Resume UPS setup | Review the interrupted change and keep the data cables connected. |
| Understand a status code | UPS monitor | Expand **NUT status details** to see what each code means. |
| Change the name of a UPS | UPS devices | Choose **Edit → Edit display name** on a connected UPS. Its NUT identifier stays the same. |
| Find a power or connection change | History → Events | Filter by UPS or event type. **Export CSV** includes matches on every page. |
| See what happened during an outage | History → Outages | Check the duration and battery minimums. Choose one UPS to compare its completed outages. |
| Check a device shutdown | History → Shutdowns | Filter by device to see the time, command and result. |
| Inspect a reading | History → Readings | Choose a measurement and hover over or tap a dot. You can also focus the chart and use the arrow keys. |
| Keep longer reading history | History → Readings | Select **Change** below the chart to keep hourly samples for 7 or 30 days. |
| Keep track of the battery | UPS devices | Choose **Edit → Edit dates**, adjust **Review after** to match the battery manual, then choose **Use date** and **Save service record**. |
| Protect the PowerAcorn server | Shutdown → This server | Check the UPS powering this server and the status of the native NUT monitor. |
| Test a real shutdown | Shutdown → Other devices | [Test shutdown](INSTALL.md#test-a-real-shutdown) can turn the device off now. Confirm with your administrator password. |
| Check a router or NAS | Shutdown → Other devices | **Test connection** checks login and permissions without requesting shutdown. |
| Check when a device would shut down | Shutdown → Other devices | **Preview** shows the threshold and command without connecting. |
| Get email alerts | Alerts | Choose **Set up email alerts**. Use **Choose events** to filter Recent alerts without changing email delivery. Use **Refresh** to see new alerts. Expand **Advanced email settings** for a custom port or private relay. |
| Troubleshoot missing readings | Troubleshooting → Details | Check the NUT server and drivers. Expand **What do these services do?** for an explanation. |
| Share data with a monitoring tool | Settings → Sharing and access | Use **Set up API access** only if another app needs the readings. Keep the token private. |
| Add a UPS | UPS devices → Add a UPS | Choose **Scan for UPS** to add a USB device or remove one from a group. Use **Remember these UPS devices** for a UPS already monitored by NUT. |
| See who is signed in | Settings → Password and sign-ins | Choose **Refresh sessions** to see the latest list of browsers. Expand **Security activity** to review past sign-ins. |
| Limit guest access | Settings → Sharing and access | Changes under **Monitor access** apply immediately to HTTPS and HTTP. |
| Save a backup | Settings → Backup and restore | Download your settings. On a new server, match the saved UPS identifiers during restore. Restored devices start with shutdown off. |
| Change theme, date, time or checklist visibility | Settings → Preferences | Changes save automatically in this browser. |
| Check for an update | Settings → About | Choose whether to include beta versions, manage daily checks or select **Check for updates**. [Update from the server](INSTALL.md#updates-and-removal). |
| Check the installed version | Below the sidebar menu or at the bottom of the monitor | Look for the version and short source ref. In **Settings → About**, expand **Technical build details** to see the binary checksum. |
