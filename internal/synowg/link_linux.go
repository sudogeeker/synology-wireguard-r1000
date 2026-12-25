package synowg

import (
	"encoding/binary"
	"errors"
	"syscall"
	"time"
)

// Use the exact interface index just verified against the ownership journal.
// A second lookup by name here could instead delete a same-name replacement.
func deleteLink(index int) error {
	if index <= 0 || index > 1<<31-1 {
		return errors.New("invalid interface index")
	}
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	timeout := syscall.NsecToTimeval(int64(5 * time.Second))
	if err = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout); err != nil {
		return err
	}
	request := struct {
		Header syscall.NlMsghdr
		Info   syscall.IfInfomsg
	}{
		Header: syscall.NlMsghdr{
			Len:   syscall.NLMSG_HDRLEN + syscall.SizeofIfInfomsg,
			Type:  syscall.RTM_DELLINK,
			Flags: syscall.NLM_F_REQUEST | syscall.NLM_F_ACK,
			Seq:   1,
		},
		Info: syscall.IfInfomsg{Index: int32(index)},
	}
	message, err := binary.Append(nil, binary.NativeEndian, request)
	if err != nil {
		return err
	}
	if err = syscall.Sendto(fd, message, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	var ack [4096]byte
	n, from, err := syscall.Recvfrom(fd, ack[:], 0)
	if err != nil {
		return err
	}
	sender, ok := from.(*syscall.SockaddrNetlink)
	replies, err := syscall.ParseNetlinkMessage(ack[:n])
	if !ok || sender.Pid != 0 || err != nil || len(replies) != 1 ||
		replies[0].Header.Seq != request.Header.Seq || replies[0].Header.Type != syscall.NLMSG_ERROR ||
		len(replies[0].Data) < 4 {
		return errors.New("invalid kernel response to link removal")
	}
	code := int32(binary.NativeEndian.Uint32(replies[0].Data))
	if code == 0 || code == -int32(syscall.ENODEV) {
		return nil
	}
	return syscall.Errno(-code)
}
