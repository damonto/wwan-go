# Qualcomm QMI service bindings

See [usage](../../README.md#qualcomm-service-messages) and [coverage notes](COVERAGE.md).

The 44 service tables define 1,143 command/response pairs and
456 indications. Counts include common capability queries wherever
the service declares them. They count wire definitions, including the
framework test services. Multiple tables can share an ID. Select the package
for the target firmware, particularly for IDs `0x0F` and `0x13`.
Service numbers above `0xFF` require a transport such as QRTR.

| Package | Service | Major | Minor | Commands | Indications | Reference table |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| [ctl](ctl/) | `0x00` | 1 | `0xB` | 16 | 5 | `control_service_v01.c` |
| [wds](wds/) | `0x01` | 1 | `0xB2` | 172 | 53 | `wireless_data_service_v01.c` |
| [dms](dms/) | `0x02` | 1 | `0x48` | 74 | 8 | `device_management_service_v01.c` |
| [nas](nas/) | `0x03` | 1 | `0x112` | 158 | 48 | `network_access_service_v01.c` |
| [qos](qos/) | `0x04` | 1 | `0x11` | 21 | 5 | `quality_of_service_v01.c` |
| [wms](wms/) | `0x05` | 1 | `0x23` | 49 | 13 | `wireless_messaging_service_v01.c` |
| [auth](auth/) | `0x07` | 1 | `0xE` | 16 | 7 | `authentication_service_v01.c` |
| [at](at/) | `0x08` | 1 | `0x4` | 5 | 4 | `access_terminal_service_v01.c` |
| [voice](voice/) | `0x09` | 2 | `0x76` | 55 | 36 | `voice_service_v02.c` |
| [cat2](cat2/) | `0x0A` | 2 | `0x24` | 20 | 8 | `card_application_toolkit_v02.c` |
| [uim](uim/) | `0x0B` | 1 | `0x5A` | 75 | 31 | `user_identity_module_v01.c` |
| [pbm](pbm/) | `0x0C` | 1 | `0x14` | 27 | 13 | `phonebook_manager_service_v01.c` |
| [ping](ping/) | `0x0F` | 1 | `0x3` | 5 | 3 | `qmi_ping_api_v01.c` |
| [test](test/) | `0x0F` | 1 | `0x7` | 10 | 4 | `test_service_v01.c` |
| [sar](sar/) | `0x11` | 1 | `0x9` | 10 | 1 | `specific_absorption_rate_v01.c` |
| [imss](imss/) | `0x12` | 1 | `0x54` | 92 | 39 | `ip_multimedia_subsystem_settings_v01.c` |
| [adc](adc/) | `0x13` | 1 | `0x0` | 5 | 4 | `qmi_adc_service_v01.c` |
| [imsqmi](imsqmi/) | `0x13` | 1 | `0x1` | 4 | 1 | `qmi_ims_vt_v01.c` |
| [sap](sap/) | `0x19` | 1 | `0x0` | 2 | 2 | `service_access_proxy_v01.c` |
| [wda](wda/) | `0x1A` | 1 | `0x18` | 19 | 1 | `wireless_data_administrative_service_v01.c` |
| [csvt](csvt/) | `0x1D` | 1 | `0x6` | 17 | 7 | `circuit_switched_video_telephony_v01.c` |
| [imsp](imsp/) | `0x1F` | 1 | `0x1` | 11 | 10 | `ip_multimedia_subsystem_presence_v01.c` |
| [imsvt](imsvt/) | `0x20` | 1 | `0x2` | 17 | 15 | `ip_multimedia_subsystem_video_telephony_v01.c` |
| [imsa](imsa/) | `0x21` | 1 | `0x27` | 16 | 18 | `ip_multimedia_subsystem_application_v01.c` |
| [coex](coex/) | `0x22` | 1 | `0x1E` | 36 | 11 | `coexistence_service_v01.c` |
| [pdc](pdc/) | `0x24` | 1 | `0xF` | 19 | 16 | `persistent_device_configuration_v01.c` |
| [imsrtp](imsrtp/) | `0x28` | 1 | `0x24` | 34 | 20 | `ip_multimedia_subsystem_rtp_v01.c` |
| [rfrpe](rfrpe/) | `0x29` | 1 | `0x2` | 5 | 0 | `radio_frequency_radiated_performance_enhancement_v01.c` |
| [dsd](dsd/) | `0x2A` | 1 | `0x3E` | 56 | 27 | `data_system_determination_v01.c` |
| [ssctl](ssctl/) | `0x2B` | 2 | `0x3` | 4 | 3 | `subsystem_control_v02.c` |
| [atp](atp/) | `0x2E` | 1 | `0x0` | 6 | 3 | `application_traffic_pairing_v01.c` |
| [dpm](dpm/) | `0x2F` | 1 | `0x6` | 3 | 0 | `data_port_mapper_v01.c` |
| [dfs](dfs/) | `0x30` | 1 | `0xA` | 18 | 6 | `data_filter_service_v01.c` |
| [uimremote](uimremote/) | `0x32` | 1 | `0x5` | 5 | 6 | `user_identity_module_remote_v01.c` |
| [lowi](lowi/) | `0x38` | 1 | `0x5` | 9 | 9 | `lowi_service_v01.c` |
| [sfs](sfs/) | `0x3D` | 1 | `0x0` | 2 | 0 | `secure_filesystem_service_v01.c` |
| [blm](blm/) | `0x43` | 1 | `0x0` | 4 | 1 | `bandwidth_limits_management_v01.c` |
| [ott](ott/) | `0x44` | 1 | `0x2` | 10 | 4 | `over_the_top_v01.c` |
| [lte](lte/) | `0x46` | 1 | `0x1` | 13 | 5 | `lte_v01.c` |
| [uimhttp](uimhttp/) | `0x47` | 1 | `0x1` | 2 | 1 | `user_identity_module_http_v01.c` |
| [antswitch](antswitch/) | `0x4A` | 1 | `0x0` | 2 | 0 | `antenna_switch_interface_v01.c` |
| [imsprivate](imsprivate/) | `0x4D` | 1 | `0x1` | 1 | 1 | `ip_multimedia_subsystem_private_service_v01.c` |
| [svs](svs/) | `0xE3` | 1 | `0x1` | 1 | 0 | `sar_vs_service_v01.c` |
| [imsdcm](imsdcm/) | `0x302` | 1 | `0xF` | 17 | 7 | `ip_multimedia_subsystem_dcm_v01.c` |

## Supplemental definitions

The same generator reads the following additions from libqmi JSON where
the host bundle lacks a table or command. These add 47 commands and
28 indications, for a total of 1,190 commands and
484 indications. No version is inferred. The NAS cell location
response also includes the NR fields from libqmi 1.30. The DMS maximum
build ID length comes from libqmi's bundled GobiAPI 1.0.40 database.

| Package | Commands | Indications | Reference |
| --- | ---: | ---: | --- |
| [loc](loc/) | 18 | 23 | `qmi-service-loc.json` |
| [oma](oma/) | 8 | 1 | `qmi-service-oma.json` |
| [pds](pds/) | 10 | 2 | `qmi-service-pds.json` |
| [ssc](ssc/) | 1 | 2 | `qmi-service-ssc.json` |
| [ctl](ctl/) | 1 | 0 | `qmi-service-ctl.json` |
| [wda](wda/) | 1 | 0 | `qmi-service-wda.json` |
| [dms](dms/) | 8 | 0 | `qmi-service-dms.json` |

## Sources and verification

The source is the optional `refs/qcom/proprietary` host bundle. Common types
are resolved through each service's referenced tables. The identical QCCI
and QCSI ping definitions are counted once. The legacy modem-side AMSS code
is outside this index. The supplemental schemas and public error and flag
names come from `refs/libqmi`. Neither tree is needed to build the Go module.

The Go module includes the generated bindings. The generator and
reference test harness are maintained separately. The differential test
compares the Go bindings against the Qualcomm host codec for the primary
tables. The check covers service IDs, command and
indication IDs and request/response pairings. Both codecs must reproduce
the same bytes for each sample. The corpus exercises mandatory fields
alone and with all optional fields. Array lengths vary through zero, short
and maximum values where the entire message fits in 16 bits.
Service-level semantics and physical device behavior require separate tests.
